package native

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"capivaraflow/internal/mailbox"
)

// Trying a connection: it is opened with what it holds, as a step would, and
// closed again. Nothing is sent, read or changed on the other side.

type dialFunc = func(ctx context.Context, addr string) (net.Conn, error)

var tries = map[string]func(ctx context.Context, cred map[string]any, dial dialFunc) error{
	"smtp": func(ctx context.Context, cred map[string]any, _ dialFunc) error {
		cl, err := openMail(ctx, cred)
		if err != nil {
			return err
		}
		defer cl.Close()
		return cl.Quit()
	},
	"imap": func(ctx context.Context, cred map[string]any, _ dialFunc) error {
		return mailbox.Try(ctx, MailAccount(cred))
	},
	"ssh": func(ctx context.Context, cred map[string]any, _ dialFunc) error {
		cl, _, err := dialSSH(ctx, cred, "")
		if err != nil {
			return err
		}
		return cl.Close()
	},
	"postgres": trySQL("postgres"),
	"mysql":    trySQL("mysql"),
	"redis": func(ctx context.Context, cred map[string]any, dial dialFunc) error {
		pool, err := redisPool(cred, dial)
		if err != nil {
			return err
		}
		defer pool.Close()
		conn, err := pool.GetContext(ctx)
		if err != nil {
			return err
		}
		defer conn.Close()
		_, err = conn.Do("PING")
		return err
	},
	"mongodb": func(ctx context.Context, cred map[string]any, dial dialFunc) error {
		client, err := openMongo(cred, dial)
		if err != nil {
			return err
		}
		defer func() { _ = client.Disconnect(context.WithoutCancel(ctx)) }()
		return client.Ping(ctx, nil)
	},
}

func trySQL(credType string) func(context.Context, map[string]any, dialFunc) error {
	return func(ctx context.Context, cred map[string]any, dial dialFunc) error {
		db, err := openSQL(credType, cred)
		if err != nil {
			return err
		}
		defer db.Close()
		return db.PingContext(context.WithValue(ctx, sqlDialKey{}, dial))
	}
}

// openMongo connects with a MongoDB connection's address, through dial.
func openMongo(cred map[string]any, dial dialFunc) (*mongo.Client, error) {
	uri := credString(cred, "uri")
	if !strings.HasPrefix(uri, "mongodb://") && !strings.HasPrefix(uri, "mongodb+srv://") {
		return nil, errors.New("the connection's address must start with mongodb:// or mongodb+srv://")
	}
	return mongo.Connect(options.Client().ApplyURI(uri).SetDialer(mongoDialer(dial)).
		SetServerSelectionTimeout(15 * time.Second).SetConnectTimeout(15 * time.Second).SetMaxPoolSize(2))
}

// CanTry says whether Try knows this type of connection.
func CanTry(credType string) bool { return tries[credType] != nil }

// Try opens a connection and closes it; dial reaches the workspace's own
// containers by name, as steps do.
func Try(ctx context.Context, credType string, cred map[string]any, dial dialFunc) error {
	try := tries[credType]
	if try == nil {
		return fmt.Errorf("a connection of type %q cannot be tested", credType)
	}
	return try(ctx, cred, dial)
}

// Trouble says in one word what kept a connection from opening: "login" (it
// answered and refused the user or the password), "address" (nobody answered
// there) or "" (something else, in the error's own words).
func Trouble(err error) string {
	var reply *textproto.Error
	var my *mysql.MySQLError
	if errors.As(err, &reply) && (reply.Code == 534 || reply.Code == 535) || errors.As(err, &my) && my.Number == 1045 {
		return "login"
	}
	text := strings.ToLower(err.Error())
	for _, s := range []string{"unable to authenticate", "refused the sign-in", "28p01", "28000", "wrongpass", "noauth", "invalid password", "authenticationfailed", "authentication failed"} {
		if strings.Contains(text, s) {
			return "login"
		}
	}
	var dns *net.DNSError
	var op *net.OpError
	if errors.As(err, &dns) || errors.As(err, &op) && op.Op == "dial" || errors.Is(err, context.DeadlineExceeded) || strings.Contains(text, "server selection") {
		return "address"
	}
	return ""
}
