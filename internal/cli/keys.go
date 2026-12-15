package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"capivaraflow/internal/app"
	"capivaraflow/internal/crypto"
)

func keygenCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: map[string]string{noConfig: "1"},
		Use:         "keygen",
		Short:       "Print a new random master key for " + crypto.EnvMasterKey,
		Long: "Print a new random master key. Store it somewhere safe (a password manager, your\n" +
			"secret store) and pass it to capivaraflow as " + crypto.EnvMasterKey + ", or put it in a file\n" +
			"and set " + crypto.EnvMasterKeyFile + ". Without it the saved connections cannot be read.",
		Run: func(cmd *cobra.Command, _ []string) { fmt.Println(crypto.GenerateKey()) },
	}
}

func (c *cli) rotateKeyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rotate-master-key",
		Short: "Re-wrap the data keys with a new master key",
		Long: "Re-wraps every workspace data key with a new master key; the connections\n" +
			"themselves are not touched. Set " + crypto.EnvMasterKey + " to the current key and\n" +
			"CAPIVARAFLOW_NEW_MASTER_KEY (or CAPIVARAFLOW_NEW_MASTER_KEY_FILE) to the new one, stop the\n" +
			"server, run this command, then start the server with the new key.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			oldKey, err := crypto.MasterKeyFromEnv()
			if err != nil {
				return err
			}
			newKey, err := crypto.ParseKey(os.Getenv("CAPIVARAFLOW_NEW_MASTER_KEY"), os.Getenv("CAPIVARAFLOW_NEW_MASTER_KEY_FILE"), "CAPIVARAFLOW_NEW_MASTER_KEY")
			if err != nil {
				return fmt.Errorf("new key: %w", err)
			}
			oldC, err := crypto.MasterCipher(oldKey)
			if err != nil {
				return err
			}
			newC, err := crypto.MasterCipher(newKey)
			if err != nil {
				return err
			}
			cfg := c.config()
			st, err := app.OpenStore(cmd.Context(), cfg, app.NewLogger(cfg), cfg.AutoMigrate)
			if err != nil {
				return err
			}
			defer st.Close()
			n, err := st.RewrapDataKeys(cmd.Context(), func(k *crypto.DataKey) ([]byte, error) {
				raw, err := crypto.Unwrap(oldC, k)
				if err != nil {
					return nil, err
				}
				return crypto.Wrap(newC, k.ID, k.WorkspaceID, raw)
			})
			if err != nil {
				return err
			}
			fmt.Printf("%d data keys re-wrapped. Start capivaraflow with the new %s.\n", n, crypto.EnvMasterKey)
			return nil
		},
	}
}
