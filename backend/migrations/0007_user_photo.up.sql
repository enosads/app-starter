-- A foto do perfil. Guarda a **chave** do arquivo, e não a URL: trocar o domínio da mídia não
-- mexe no banco.
ALTER TABLE users ADD COLUMN photo_key text;
