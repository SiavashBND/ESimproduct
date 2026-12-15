package db

import (
	"io/fs"

	migrations "github.com/siavashbnd/esimproduct/backend/db"
)

func subFS() (fs.FS, error) { return fs.Sub(migrations.Migrations, "migrations") }
