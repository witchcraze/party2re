// Command migrate applies the pending migrations to the database of PARTY2_DB_DSN, for tests that
// run without the server.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/migrations"
)

func main() {
	cfg, err := database.ConfigFromEnvironment()
	if err == nil {
		err = database.Migrate(context.Background(), cfg, migrations.Files, func(version string) {
			fmt.Println("==> Applying migration", version)
		})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	fmt.Println("==> The database schema is up to date.")
}
