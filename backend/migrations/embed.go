// Package migrations embute os arquivos .sql no binário para que a migração
// possa rodar no start em produção sem depender do CLI.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
