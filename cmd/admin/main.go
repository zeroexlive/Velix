// Command admin bootstraps the first staff account directly against
// PostgreSQL (there is no public staff sign-up). Password is read from
// VELIX_STAFF_PASSWORD to keep it out of argv; rotate after first login
// and enrol MFA immediately (staff MFA is mandatory).
//
//	Usage: VELIX_DATABASE_URL=... VELIX_STAFF_PASSWORD=... \
//	  admin create-staff -email ops@example.com -roles platform_owner
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/identity"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "create-staff" {
		fmt.Fprintln(os.Stderr, "usage: admin create-staff -email <email> -roles <role[,role]>")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("create-staff", flag.ExitOnError)
	email := fs.String("email", "", "staff email")
	roles := fs.String("roles", "", "comma-separated staff roles")
	locale := fs.String("locale", "en", "locale")
	_ = fs.Parse(os.Args[2:])
	url := os.Getenv("VELIX_DATABASE_URL")
	password := os.Getenv("VELIX_STAFF_PASSWORD")
	if url == "" || *email == "" || *roles == "" || password == "" {
		fmt.Fprintln(os.Stderr, "VELIX_DATABASE_URL, VELIX_STAFF_PASSWORD, -email and -roles are required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := auth.NewPostgresStore(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		os.Exit(1)
	}
	defer store.Pool.Close()
	svc := auth.NewService(store, nil, nil)
	res, err := svc.ProvisionStaff(ctx, *email, strings.Split(*roles, ","), *locale)
	if err != nil {
		fmt.Fprintln(os.Stderr, "provision:", err)
		os.Exit(1)
	}
	hash, err := auth.HashPassword(password, svc.Params)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := store.UpdatePassword(ctx, identity.RealmStaff, res.Account.UID, hash); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	now := time.Now().UTC()
	if err := store.UpdateStatus(ctx, identity.RealmStaff, res.Account.UID, "active", &now); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("staff created uid=%s email=%s roles=%s (MFA enrolment required at first login)\n",
		res.Account.UID, res.Account.Email, *roles)
}
