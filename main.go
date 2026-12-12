// Command llmflow is a single self-contained binary that serves the REST
// API, the web interface, the scheduler and the workflow workers.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"llmflow/internal/app"
	"llmflow/internal/auth"
	"llmflow/internal/config"
	"llmflow/internal/domain"
)

const usage = `llmflow — AI-built workflow automation

Usage:
  llmflow [serve]              start the server (default)
  llmflow migrate [status]     apply database migrations or show their status
  llmflow user create          create a user (interactive; --admin for an administrator)
  llmflow version              print the version

Configuration comes from LLMFLOW_* environment variables (see README).
`

func main() {
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "migrate":
		err = migrate(args)
	case "user":
		err = user(args)
	case "version":
		fmt.Println(app.Version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a, err := app.New(ctx, config.Load())
	if err != nil {
		return err
	}
	return a.Run(ctx)
}

func migrate(args []string) error {
	cfg := config.Load()
	log := app.NewLogger(cfg)
	ctx := context.Background()
	if len(args) > 0 && args[0] == "status" {
		st, err := app.OpenStore(ctx, cfg, log, false)
		if err != nil {
			return err
		}
		defer st.Close()
		applied, pending, err := st.MigrationStatus(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("applied: %v\npending: %v\n", applied, pending)
		return nil
	}
	st, err := app.OpenStore(ctx, cfg, log, true)
	if err != nil {
		return err
	}
	return st.Close()
}

func user(args []string) error {
	if len(args) == 0 || args[0] != "create" {
		return fmt.Errorf("usage: llmflow user create [--admin] [--email x --name y]")
	}
	fs := flag.NewFlagSet("user create", flag.ExitOnError)
	admin := fs.Bool("admin", false, "make the user an instance administrator")
	email := fs.String("email", "", "e-mail")
	name := fs.String("name", "", "name")
	_ = fs.Parse(args[1:])
	in := bufio.NewReader(os.Stdin)
	ask := func(label string, cur *string) {
		for strings.TrimSpace(*cur) == "" {
			fmt.Print(label + ": ")
			s, _ := in.ReadString('\n')
			*cur = strings.TrimSpace(s)
		}
	}
	ask("E-mail", email)
	ask("Name", name)
	pw := os.Getenv("LLMFLOW_NEW_PASSWORD")
	ask("Password (min. 8 characters)", &pw)
	if err := auth.ValidatePassword(pw); err != nil {
		return err
	}
	cfg := config.Load()
	ctx := context.Background()
	st, err := app.OpenStore(ctx, cfg, app.NewLogger(cfg), true)
	if err != nil {
		return err
	}
	defer st.Close()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	u := &domain.User{Email: *email, Name: *name, PasswordHash: hash}
	n, _ := st.CountUsers(ctx)
	if n == 0 {
		if _, err := st.Bootstrap(ctx, u, "My workspace"); err != nil {
			return err
		}
	} else {
		u.IsAdmin = *admin
		if err := st.CreateUser(ctx, u); err != nil {
			return err
		}
		if _, err := st.CreateWorkspace(ctx, u.Name+"'s workspace", u.ID); err != nil {
			return err
		}
	}
	fmt.Printf("user %s created (admin: %v)\n", u.Email, u.IsAdmin)
	return nil
}
