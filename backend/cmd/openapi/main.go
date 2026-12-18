// Command openapi escreve o contrato da API em JSON, sem servidor nem banco.
//
// É a fonte dos modelos dos dois apps: ver `make api-gen` e docs/adr/09-generated-models.md.
package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/enosads/app-starter/backend/internal/api"
)

func main() {
	spec, err := api.NewServer(api.Deps{Log: slog.New(slog.DiscardHandler)}).OpenAPI()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(append(spec, '\n')); err != nil {
		os.Exit(1)
	}
}
