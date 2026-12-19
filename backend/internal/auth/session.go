package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// inTx grava tudo ou nada: senha trocada com as sessões antigas de pé, ou conta apagada pela
// metade, é pior do que o erro. Sem pool (teste com banco de mentira), roda direto.
func (s *Service) inTx(ctx context.Context, work func(sqlc.Querier) error) error {
	if s.pool == nil {
		return work(s.q)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return work(sqlc.New(tx)) })
}

// Refresh troca o refresh token por um novo (ADR 05).
//
// Token já trocado que reaparece tem duas explicações. Ou a resposta da troca se perdeu na
// rede, e o app só tem o antigo; ou alguém o copiou. O que separa as duas é se o substituto
// **chegou a ser usado**: não foi, ele dá lugar a outro; foi, a conta inteira sai. Em nenhum
// dos casos ficam dois tokens valendo, então a cópia roubada aparece na renovação seguinte.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (Session, error) {
	var session Session
	refused := false // à parte do erro: a recusa por roubo precisa **gravar** a revogação
	err := s.inTx(ctx, func(q sqlc.Querier) error {
		record, err := q.LockRefreshToken(ctx, HashRefreshToken(refreshToken))
		if errors.Is(err, pgx.ErrNoRows) {
			refused = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("looking up the refresh token: %w", err)
		}
		if time.Now().After(record.ExpiresAt) {
			refused = true
			return nil
		}
		if record.RevokedAt != nil {
			if record.ReplacedBy == nil && !record.Superseded {
				// Saiu da conta ou trocou a senha: vale nada, mas não é indício de roubo.
				refused = true
				return nil
			}
			var replaced int64
			if !record.Superseded {
				if replaced, err = q.SupersedeRefreshToken(ctx, *record.ReplacedBy); err != nil {
					return fmt.Errorf("superseding the token: %w", err)
				}
			}
			if replaced == 0 {
				s.log.Warn("refresh token reuse detected", "user_id", record.UserID)
				refused = true
				if err := q.RevokeUserRefreshTokens(ctx, record.UserID); err != nil {
					return fmt.Errorf("revoking the sessions: %w", err)
				}
				return nil
			}
		}
		user, err := q.GetUserByID(ctx, record.UserID)
		// Só "não existe" mata a sessão. Banco fora respondido como token inválido vira 401,
		// e 401 na renovação faz o app deslogar a pessoa.
		if errors.Is(err, pgx.ErrNoRows) {
			refused = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("looking up the user: %w", err)
		}
		issued, id, err := s.newSession(ctx, q, user)
		if err != nil {
			return err
		}
		if err := q.RotateRefreshToken(ctx, sqlc.RotateRefreshTokenParams{ID: record.ID, ReplacedBy: &id}); err != nil {
			return fmt.Errorf("rotating the token: %w", err)
		}
		session = issued
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	if refused {
		return Session{}, ErrInvalidToken
	}
	return session, nil
}

func (s *Service) issueSession(ctx context.Context, user sqlc.User) (Session, error) {
	session, _, err := s.newSession(ctx, s.q, user)
	return session, err
}

// newSession devolve também o id do refresh token, que a troca aponta como substituto.
func (s *Service) newSession(ctx context.Context, q sqlc.Querier, user sqlc.User) (Session, uuid.UUID, error) {
	access, expiresAt, err := GenerateAccessToken(s.jwtSecret, user.ID, s.accessTTL)
	if err != nil {
		return Session{}, uuid.Nil, err
	}
	refresh, hash, err := GenerateRefreshToken()
	if err != nil {
		return Session{}, uuid.Nil, err
	}
	record, err := q.CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		UserID:    user.ID,
		TokenHash: hash,
		ExpiresAt: time.Now().Add(s.refreshTTL),
	})
	if err != nil {
		return Session{}, uuid.Nil, fmt.Errorf("storing the refresh token: %w", err)
	}
	return Session{
		User:            user,
		AccessToken:     access,
		AccessExpiresAt: expiresAt,
		RefreshToken:    refresh,
	}, record.ID, nil
}
