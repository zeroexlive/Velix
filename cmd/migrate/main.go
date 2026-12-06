// Command migrate applies/statuses PostgreSQL migrations.
// Usage: VELIX_DATABASE_URL=postgres://... migrate [-dir migrations] [apply|status]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/platform/migrate"
)

func main() {
	dir := flag.String("dir", "migrations", "migrations directory")
	flag.Parse()
	cmd := "apply"
	if flag.NArg() > 0 {
		cmd = flag.Arg(0)
	}
	url := os.Getenv("VELIX_DATABASE_URL")
	if url == "" {
		fmt.Fprintln(os.Stderr, "VELIX_DATABASE_URL required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		os.Exit(1)
	}
	defer pool.Close()
	migs, err := migrate.Load(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "load:", err)
		os.Exit(1)
	}
	db := migrate.PGDB{Pool: pool}
	switch cmd {
	case "status":
		statuses, err := migrate.Statuses(ctx, db, migs)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, st := range statuses {
			state := "pending"
			if st.Applied {
				state = "applied"
			}
			fmt.Printf("%s %s %s\n", state, st.Name, st.Checksum[:12])
		}
	case "apply":
		done, err := migrate.Apply(ctx, db, migs)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if len(done) == 0 {
			fmt.Println("no pending migrations")
		}
		for _, name := range done {
			fmt.Println("applied", name)
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown command", cmd)
		os.Exit(2)
	}
}
