// Command adminctl creates accounts from the command line. It is how the first
// administrator is created (there is no sign-up), locally or as a one-off ECS task.
//
//	DATABASE_URL=postgres://... PASSWORD='...' adminctl create-user \
//	    -employee-id 1001 -first สมชาย -last ใจดี -org "ฝ่ายบริหาร" -role admin -mobile 0812345678
//
// The password is read from the PASSWORD environment variable, or from the first
// line of standard input; never from a flag (flags end up in shell history and
// process listings).
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"carbooking/internal/auth"
	"carbooking/internal/store"
)

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

var mobileRE = regexp.MustCompile(`^[0-9]{10}$`)

func run(args []string, getenv func(string) string, stdin *os.File) error {
	if len(args) == 0 || args[0] != "create-user" {
		return errors.New("usage: adminctl create-user -employee-id ID -first NAME -last NAME -org NAME -role user|approver|admin|driver -mobile 10DIGITS [-email E] [-org-short S] [-must-change=false]")
	}
	fs := flag.NewFlagSet("create-user", flag.ContinueOnError)
	var (
		emp        = fs.String("employee-id", "", "employee id (login name)")
		first      = fs.String("first", "", "first name")
		last       = fs.String("last", "", "last name")
		org        = fs.String("org", "", "organisation name (created if missing)")
		orgShort   = fs.String("org-short", "", "organisation short name (default: same as -org)")
		role       = fs.String("role", "", "user | approver | admin | driver")
		mobile     = fs.String("mobile", "", "10-digit mobile number")
		email      = fs.String("email", "", "email (optional)")
		mustChange = fs.Bool("must-change", true, "force a password change at first login")
	)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	for name, v := range map[string]string{"-employee-id": *emp, "-first": *first, "-last": *last, "-org": *org} {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	switch auth.Role(*role) {
	case auth.RoleUser, auth.RoleApprover, auth.RoleAdmin, auth.RoleDriver:
	default:
		return fmt.Errorf("-role must be user, approver, admin or driver")
	}
	if !mobileRE.MatchString(*mobile) {
		return errors.New("-mobile must be 10 digits")
	}
	url := getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}

	password := getenv("PASSWORD")
	if password == "" {
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		password = strings.TrimRight(line, "\r\n")
	}
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}
	hash, err := auth.DefaultHasher.Hash(password)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	short := *orgShort
	if short == "" {
		short = *org
	}
	id, err := store.New(pool).CreateUser(ctx, store.NewUser{
		EmployeeID: strings.TrimSpace(*emp), PasswordHash: hash, FirstName: *first, LastName: *last,
		OrgName: *org, OrgShortName: short, Role: auth.Role(*role), Mobile: *mobile, Email: *email, MustChange: *mustChange,
	})
	if err != nil {
		return err
	}
	fmt.Printf("created user %s (employee id %s, role %s)\n", id, *emp, *role)
	return nil
}
