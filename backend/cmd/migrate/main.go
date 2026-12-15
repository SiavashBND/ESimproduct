// Command migrate applies or rolls back database migrations: `migrate up` | `migrate down`.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/db"
)

func main() {
	url := os.Getenv("DATABASE_URL")
	if url == "" || len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: DATABASE_URL=... migrate up|down")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "up":
		err = db.Migrate(context.Background(), url)
	case "down":
		err = db.MigrateDown(context.Background(), url)
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}
