package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"llmflow/internal/app"
	"llmflow/internal/auth"
	"llmflow/internal/domain"
)

func (c *cli) serveCmd(fs *pflag.FlagSet) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the server (default command)",
		RunE:  func(cmd *cobra.Command, _ []string) error { return c.serve(cmd.Context()) },
	}
	cmd.Flags().AddFlagSet(fs) // same flag objects as the root command
	return cmd
}

func (c *cli) serve(parent context.Context) error {
	if parent == nil {
		parent = context.Background()
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	a, err := app.New(ctx, c.config())
	if err != nil {
		return err
	}
	return a.Run(ctx)
}

func (c *cli) migrateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Apply pending database migrations",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := c.config()
			st, err := app.OpenStore(cmd.Context(), cfg, app.NewLogger(cfg), true)
			if err != nil {
				return err
			}
			return st.Close()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show applied and pending migrations",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := c.config()
			st, err := app.OpenStore(cmd.Context(), cfg, app.NewLogger(cfg), false)
			if err != nil {
				return err
			}
			defer st.Close()
			applied, pending, err := st.MigrationStatus(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Printf("applied: %v\npending: %v\n", applied, pending)
			return nil
		},
	})
	return cmd
}

func (c *cli) userCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "user", Short: "Manage users"}
	var email, name string
	var admin bool
	create := &cobra.Command{
		Use:   "create",
		Short: "Create a user (the first user becomes administrator and gets a workspace)",
		Long:  "Create a user. Missing values are asked interactively; the password can come from LLMFLOW_NEW_PASSWORD.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			in := bufio.NewReader(os.Stdin)
			ask := func(label string, cur *string) {
				for strings.TrimSpace(*cur) == "" {
					fmt.Print(label + ": ")
					s, err := in.ReadString('\n')
					*cur = strings.TrimSpace(s)
					if err != nil && *cur == "" {
						return
					}
				}
			}
			ask("E-mail", &email)
			ask("Name", &name)
			pw := os.Getenv("LLMFLOW_NEW_PASSWORD")
			ask("Password (min. 8 characters)", &pw)
			if err := auth.ValidatePassword(pw); err != nil {
				return err
			}
			cfg := c.config()
			ctx := cmd.Context()
			st, err := app.OpenStore(ctx, cfg, app.NewLogger(cfg), true)
			if err != nil {
				return err
			}
			defer st.Close()
			hash, err := auth.HashPassword(pw)
			if err != nil {
				return err
			}
			u := &domain.User{Email: email, Name: name, PasswordHash: hash}
			if n, _ := st.CountUsers(ctx); n == 0 {
				if _, err := st.Bootstrap(ctx, u, "My workspace"); err != nil {
					return err
				}
			} else {
				u.IsAdmin = admin
				if err := st.CreateUser(ctx, u); err != nil {
					return err
				}
				if _, err := st.CreateWorkspace(ctx, u.Name+"'s workspace", u.ID); err != nil {
					return err
				}
			}
			fmt.Printf("user %s created (admin: %v)\n", u.Email, u.IsAdmin)
			return nil
		},
	}
	create.Flags().StringVar(&email, "email", "", "e-mail")
	create.Flags().StringVar(&name, "name", "", "display name")
	create.Flags().BoolVar(&admin, "admin", false, "make the user an instance administrator")
	cmd.AddCommand(create)
	return cmd
}

func (c *cli) configCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "config",
		Short: "Print the effective configuration (secrets hidden)",
		RunE: func(*cobra.Command, []string) error {
			if f := c.v.ConfigFileUsed(); f != "" {
				fmt.Println("# file:", f)
			} else {
				fmt.Println("# no config file found; using flags, environment and defaults")
			}
			keys := c.v.AllKeys()
			sort.Strings(keys)
			for _, k := range keys {
				val := fmt.Sprint(c.v.Get(k))
				if (strings.Contains(k, "key") || strings.Contains(k, "dsn")) && val != "" {
					val = "********"
				}
				fmt.Printf("%s = %s\n", k, val)
			}
			return nil
		},
	}
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run:   func(*cobra.Command, []string) { fmt.Println(app.Version) },
	}
}
