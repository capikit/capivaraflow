package native

import (
	"context"
	"errors"
	"strconv"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/mailbox"
	"capivaraflow/internal/nodes"
)

// MailAccount builds the mailbox account of an "imap" connection.
func MailAccount(cred map[string]any) mailbox.Account {
	port, _ := strconv.Atoi(credString(cred, "port"))
	return mailbox.Account{Host: credString(cred, "host"), Port: port, User: credString(cred, "username"),
		Password: credString(cred, "password"), Security: credString(cred, "security"), Insecure: cred["insecure"] == true}
}

func mailItems(ms []map[string]any) []domain.Item {
	out := make([]domain.Item, len(ms))
	for i, m := range ms {
		out[i] = m
	}
	return out
}

const mailShape = `{uid, id, folder, from, fromAddress, to:[...], cc:[...], subject, date, receivedAt, text, html, read, size, attachments:[{name,type,size}]}`

func emailRead() nodes.Node {
	return define(nodes.Descriptor{
		Type: "email.read", DisplayName: "Read e-mails", Category: "communication", Icon: "mail", Risk: nodes.RiskRead,
		RiskBy:      &nodes.RiskBy{Param: "markRead", Values: map[string]nodes.Risk{"true": nodes.RiskWrite, "false": nodes.RiskRead}},
		Description: "Reads the latest messages of a mailbox, one item per message.",
		Credentials: []string{"imap"},
		Params: []nodes.ParamSpec{
			{Name: "folder", Label: "Folder", Type: nodes.TString, Default: "INBOX"},
			{Name: "unread", Label: "Only unread", Type: nodes.TBoolean, Default: true},
			{Name: "limit", Label: "At most", Type: nodes.TNumber, Default: 20},
			{Name: "markRead", Label: "Mark as read", Type: nodes.TBoolean, Default: false, NoExpr: true,
				Description: "Messages read by this step stop counting as unread in the mailbox."},
		},
		AgentHints: `Needs a credential of type imap. Output, oldest first, one item per message: ` + mailShape + `. ` +
			`Attachments come by name only, not their content. To start a workflow when mail arrives use the trigger "trigger.email" instead. Example: {"folder":"INBOX","unread":true,"limit":10}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if err != nil {
			return nil, err
		}
		if cred == nil {
			return nil, errors.New("select a mailbox connection for this step")
		}
		folder, _ := c.String("folder", 0)
		unread, _ := c.Bool("unread", 0)
		limit, _ := c.Number("limit", 0)
		mark, _ := c.Raw("markRead").(bool)
		if c.Check() {
			mark = false
		}
		res, err := mailbox.Read(c.Ctx(), MailAccount(cred), mailbox.Query{Folder: folder, Unread: unread, Limit: int(limit), MarkRead: mark})
		if err != nil {
			return nil, err
		}
		out := mailItems(res.Messages)
		for _, m := range out {
			nodes.From(c, m) // read once for all of the input
		}
		return nodes.Main(out), nil
	})
}

func emailTrigger() nodes.Node {
	return define(nodes.Descriptor{
		Type: "trigger.email", DisplayName: "When an e-mail arrives", Category: "trigger", Icon: "mail", Kind: nodes.KindTrigger,
		Description: "Checks a mailbox every few minutes and starts the workflow with the messages that arrived since the last check.",
		Credentials: []string{"imap"},
		Params: []nodes.ParamSpec{
			{Name: "folder", Label: "Folder", Type: nodes.TString, Default: "INBOX", NoExpr: true},
			{Name: "minutes", Label: "Check every (minutes)", Type: nodes.TNumber, Default: 2, NoExpr: true},
			{Name: "maxPerCheck", Advanced: true, Label: "Most messages per run", Type: nodes.TNumber, Default: 20, NoExpr: true},
		},
		AgentHints: `Needs a credential of type imap. The published + active workflow checks the folder and remembers the last message it saw, so each message starts at most one run; ` +
			`mail that was there before the workflow became active starts nothing. One run per check with new mail; the step outputs one item per message, oldest first: ` + mailShape + `. ` +
			`It does not mark messages as read. A test run reads the newest message of the folder. Example: {"folder":"INBOX","minutes":2}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		in := c.Input()
		if len(in) == 1 {
			if list, ok := in[0]["messages"].([]any); ok {
				out := make([]domain.Item, 0, len(list))
				for _, e := range list {
					if m, ok := e.(map[string]any); ok {
						out = append(out, m)
					}
				}
				return nodes.Main(out), nil
			}
		}
		_, cred, err := c.Credential()
		if err != nil {
			return nil, err
		}
		if cred == nil {
			return nil, errors.New("select a mailbox connection for this step")
		}
		folder, _ := c.Raw("folder").(string)
		res, err := mailbox.Read(c.Ctx(), MailAccount(cred), mailbox.Query{Folder: folder, Limit: 1})
		if err != nil {
			return nil, err
		}
		c.Log("test run: the newest message of the folder")
		return nodes.Main(mailItems(res.Messages)), nil
	})
}

// ReadMail is mailbox.Read for the scheduler's check (replaced in tests).
var ReadMail = func(ctx context.Context, a mailbox.Account, q mailbox.Query) (mailbox.Result, error) {
	return mailbox.Read(ctx, a, q)
}
