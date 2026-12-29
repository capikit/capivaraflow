package ctl

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// httpsStatus mirrors dnscert.Status.
type httpsStatus struct {
	Enabled  bool       `json:"enabled"`
	Provider string     `json:"provider"`
	Domain   string     `json:"domain"`
	IP       string     `json:"ip"`
	AutoIP   bool       `json:"autoIp"`
	State    string     `json:"state"`
	Error    string     `json:"error"`
	NextTry  *time.Time `json:"nextTry"`
	NotAfter *time.Time `json:"notAfter"`
	Issuer   string     `json:"issuer"`
	Resolves *bool      `json:"resolves"`
	URLs     []string   `json:"urls"`
	Closed   string     `json:"closed,omitempty"`
	Detected string     `json:"detected"`
}

func printHTTPS(st httpsStatus) {
	if !st.Enabled {
		fmt.Println("HTTPS through DNS is off.")
		if st.Detected != "" {
			fmt.Printf("This server's address on its network is %s.\n", st.Detected)
		}
		return
	}
	ip := st.IP
	if st.AutoIP {
		ip += " (follows the server's address)"
	}
	fmt.Printf("Name:        %s (%s)\nPoints at:   %s\n", st.Domain, st.Provider, ip)
	switch st.State {
	case "issued":
		line := "issued"
		if st.Issuer != "" {
			line += " by " + st.Issuer
		}
		if st.NotAfter != nil {
			line += ", valid until " + st.NotAfter.Local().Format("2006-01-02")
		}
		fmt.Println("Certificate: " + line)
	case "error":
		fmt.Println("Certificate: failed: " + st.Error)
	default:
		fmt.Println("Certificate: being requested (takes a minute or two)")
	}
	if st.State != "error" && st.Error != "" {
		fmt.Println("Last renewal failed: " + st.Error)
	}
	if st.NextTry != nil {
		fmt.Println("Next try:    " + st.NextTry.Local().Format("2006-01-02 15:04"))
	}
	for i, u := range st.URLs {
		label := "             "
		if i == 0 {
			label = "Open:        "
		}
		fmt.Println(label + u)
	}
	switch st.Closed {
	case "ports":
		fmt.Println("\nNobody on the network can open this name yet: capivaraflow answers only inside")
		fmt.Println("the server and may not open port 443. Run this on the server:")
		fmt.Println("  sudo capi local install --public-ports")
	case "address":
		fmt.Println("\nNobody on the network can open this name yet: capivaraflow answers only inside")
		fmt.Println("the server. Write this in its settings file and restart it:")
		fmt.Println("  address: 0.0.0.0")
	}
	if st.Resolves != nil && !*st.Resolves {
		fmt.Println("\nThis server's DNS does not answer the name with that address. Many routers drop")
		fmt.Println("public names that point at private addresses (DNS rebind protection): allow the")
		fmt.Println("name in the router, or use another DNS server on the devices.")
	}
}

func httpsCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "https",
		Short: "HTTPS on a private network, with a certificate proved through DNS (administrators)",
		Long: `Gives capivaraflow a certificate browsers trust when the server is only reachable
inside a private network. The name comes from a DNS service you have a free
account on (DuckDNS or deSEC); capivaraflow points it at this server's private
address and proves it to the CA by writing a DNS record there, so nothing has
to be reachable from the internet. The certificate also covers the names
right under it (shop.my-home.duckdns.org), for containers and apps.

The name only works where the private address is reachable: on the same
network or through a VPN.`,
		Example: `  capi admin https
  capi admin https set --provider duckdns --domain my-home
  capi admin https renew
  capi admin https off`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var st httpsStatus
			if err := c.Do(cmd.Context(), "GET", "/https", nil, &st); err != nil {
				return err
			}
			return render(output, st, func(*table) { printHTTPS(st) })
		},
	}
	outputFlag(cmd, &output)
	cmd.AddCommand(httpsSetCmd(), httpsRenewCmd(), httpsOffCmd())
	return cmd
}

func httpsSetCmd() *cobra.Command {
	var provider, name, ip, tokenFile string
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Turn it on, or change the name, the token or the address",
		Long: `Points the name at this server and requests the certificate. The token of
your account at the DNS service is asked on the terminal without echo, or
read from --token-file (- is standard input); it is kept sealed on the
server. Changing only the address keeps the saved token.`,
		Example: `  capi admin https set --provider duckdns --domain my-home
  capi admin https set --provider desec --domain my-home.dedyn.io --token-file token.txt
  capi admin https set --provider duckdns --domain my-home --ip 192.168.0.10`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var cur httpsStatus
			if err := c.Do(cmd.Context(), "GET", "/https", nil, &cur); err != nil {
				return err
			}
			if provider == "" {
				provider = cur.Provider
			}
			if name == "" {
				name = cur.Domain
			}
			if provider == "" || name == "" {
				return fmt.Errorf("--provider (duckdns or desec) and --domain are required")
			}
			token := ""
			switch {
			case tokenFile == "-":
				b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
				if err != nil {
					return err
				}
				token = string(b)
			case tokenFile != "":
				b, err := os.ReadFile(tokenFile)
				if err != nil {
					return err
				}
				token = string(b)
			case !cur.Enabled || cur.Provider != provider:
				if !term.IsTerminal(int(os.Stdin.Fd())) {
					return fmt.Errorf("the token is required: pass --token-file (- reads standard input)")
				}
				if token, err = readHidden("Token of your " + provider + " account"); err != nil {
					return err
				}
			}
			in := map[string]any{"provider": provider, "domain": name, "token": strings.TrimSpace(token), "ip": ip}
			if !cmd.Flags().Changed("ip") && !cur.AutoIP && cur.Domain != "" {
				in["ip"] = cur.IP
			}
			var st httpsStatus
			if err := c.Do(cmd.Context(), "PUT", "/https", in, &st); err != nil {
				return err
			}
			printHTTPS(st)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&provider, "provider", "", "DNS service: duckdns or desec")
	f.StringVar(&name, "domain", "", "the name: my-home, my-home.duckdns.org, my-home.dedyn.io")
	f.StringVar(&ip, "ip", "", "address the name points at (empty: follow the server's own address)")
	f.StringVar(&tokenFile, "token-file", "", "file with the token of the account (- reads standard input)")
	return cmd
}

func httpsRenewCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "renew",
		Short:   "Request the certificate again now",
		Example: `  capi admin https renew`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "POST", "/https/renew", nil, nil); err != nil {
				return err
			}
			fmt.Println("Requested; capi admin https shows the result in a minute or two.")
			return nil
		},
	}
}

func httpsOffCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "off",
		Short:   "Turn it off: forgets the token and deletes the certificate",
		Example: `  capi admin https off`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			if err := c.Do(cmd.Context(), "DELETE", "/https", nil, nil); err != nil {
				return err
			}
			fmt.Println("HTTPS through DNS is off.")
			return nil
		},
	}
}
