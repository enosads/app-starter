-- O token que foi trocado mas cuja resposta se perdeu no caminho. O app tenta de novo com o
-- anterior, e este dá lugar a um terceiro. Reapresentado, é indício de roubo.
ALTER TABLE refresh_tokens ADD COLUMN superseded boolean NOT NULL DEFAULT false;
