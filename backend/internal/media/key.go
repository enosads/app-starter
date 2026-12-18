package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Sem assinatura, a chave devolvida pelo presign seria só um caminho: bastaria
// mandar a chave de outra pessoa no POST /v1/posts para publicar a foto dela
// como sua — ou mandar "avatars/<vítima>.jpg" para dentro de um post público.
//
// Conferir só o prefixo não resolve (não impede o roubo entre pares), e dar HEAD
// no objeto também não (prova que existe, não quem subiu). Então a chave sai
// daqui assinada: um HMAC sobre (chave, dono, validade), embutido na própria
// string. O cliente recebe um blob opaco e só o devolve — mesmo espírito do
// cursor de paginação.
//
// A alternativa era uma tabela media_uploads, que daria a mesma garantia e ainda
// serviria ao job de órfãos (docs/02-arquitetura.md §4). Fica para quando esse
// job existir: por ora isto não custa tabela nem ida ao banco.

var (
	ErrKeyInvalid = errors.New("invalid media")
	ErrKeyExpired = errors.New("expired media")
	// ErrKeyForeign é o caso que interessa: assinatura boa, dono errado.
	ErrKeyForeign = errors.New("media uploaded by another account")
)

// Signer assina e confere as chaves. Os dois drivers embutem um.
type Signer struct{ Secret []byte }

// Sign devolve "<chave>.<validade>.<hmac>", tudo em base64url sem padding, para
// a string caber numa URL e num JSON sem escape.
func (s Signer) Sign(key string, userID uuid.UUID, exp time.Time) string {
	expUnix := strconv.FormatInt(exp.Unix(), 10)
	payload := encodeSegment(key) + "." + encodeSegment(expUnix)
	return payload + "." + encodeSegment(string(s.mac(key, userID, expUnix)))
}

// Verify devolve a chave real. A ordem das checagens importa pouco para a
// segurança (todas recusam), mas muito para a mensagem: distinguir expirada de
// alheia é o que permite ao app dizer algo útil.
func (s Signer) Verify(signed string, userID uuid.UUID, now time.Time) (string, error) {
	parts := strings.Split(signed, ".")
	if len(parts) != 3 {
		return "", ErrKeyInvalid
	}
	key, err := decodeSegment(parts[0])
	if err != nil {
		return "", ErrKeyInvalid
	}
	expRaw, err := decodeSegment(parts[1])
	if err != nil {
		return "", ErrKeyInvalid
	}
	sig, err := decodeSegment(parts[2])
	if err != nil {
		return "", ErrKeyInvalid
	}

	// Comparação em tempo constante: comparar assinatura com == vaza, pelo
	// tempo, quantos bytes iniciais o atacante acertou.
	if !hmac.Equal([]byte(sig), s.mac(key, userID, expRaw)) {
		// A assinatura não bate. Pode ser adulteração, mas o caso comum é uma
		// chave legítima de outra conta — o userID entra no MAC justamente para
		// que isso não passe.
		return "", ErrKeyForeign
	}

	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil {
		return "", ErrKeyInvalid
	}
	if now.After(time.Unix(exp, 0)) {
		return "", ErrKeyExpired
	}

	// Defesa em profundidade: a assinatura já cobre a chave, então um caminho
	// com ".." não teria como ser forjado. Mas se um dia a chave passar a ser
	// montada de outro jeito, este limite continua valendo.
	if strings.Contains(key, "..") || strings.HasPrefix(key, "/") {
		return "", ErrKeyInvalid
	}
	return key, nil
}

// HasPrefix confere a finalidade da chave: a do post não pode ser a de um
// avatar, nem o contrário.
func HasPrefix(key, prefix string) bool {
	return strings.HasPrefix(key, prefix+"/")
}

func (s Signer) mac(key string, userID uuid.UUID, exp string) []byte {
	m := hmac.New(sha256.New, s.Secret)
	// Separador que não ocorre nos campos, para "ab|c" e "a|bc" não colidirem.
	// Erro descartado à vista: `hash.Hash.Write` nunca falha (é o mesmo que
	// `macState`, em `api/apple.go`, faz pelo mesmo motivo).
	_, _ = fmt.Fprintf(m, "%s|%s|%s", key, userID, exp)
	return m.Sum(nil)
}

func encodeSegment(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func decodeSegment(s string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	return string(raw), err
}
