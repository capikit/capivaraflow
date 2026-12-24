package native

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// The user's own MongoDB, reached through a connection. Filters, documents
// and changes are written as JSON (MongoDB's extended JSON, so
// {"_id": {"$oid": "..."}} and {"$date": "..."} work).

var mongoRisk = map[string]nodes.Risk{
	"find": nodes.RiskRead, "count": nodes.RiskRead, "aggregate": nodes.RiskRead,
	"insert": nodes.RiskWrite, "update": nodes.RiskWrite, "delete": nodes.RiskDestructive,
}

type mongoDialer func(ctx context.Context, addr string) (net.Conn, error)

func (d mongoDialer) DialContext(ctx context.Context, _, addr string) (net.Conn, error) {
	return d(ctx, addr)
}

// mongoDoc reads a setting as a document: an object, or JSON text. Empty
// gives an empty document.
func mongoDoc(v any, what string) (bson.D, error) {
	if s, ok := v.(string); ok {
		if strings.TrimSpace(s) == "" {
			return bson.D{}, nil
		}
		var d bson.D
		if err := bson.UnmarshalExtJSON([]byte(s), false, &d); err != nil {
			return nil, fmt.Errorf("%s must be a JSON object: %w", what, err)
		}
		return d, nil
	}
	if v == nil {
		return bson.D{}, nil
	}
	if _, ok := v.(map[string]any); !ok {
		return nil, fmt.Errorf("%s must be a JSON object", what)
	}
	return mongoDoc(jsonText(v), what)
}

// mongoList reads a setting as a list of documents (one object counts as a
// list of one).
func mongoList(v any, what string) ([]bson.D, error) {
	if s, ok := v.(string); ok {
		parsed, ok := parseJSON(s)
		if !ok {
			return nil, fmt.Errorf("%s must be JSON", what)
		}
		v = parsed
	}
	list, ok := v.([]any)
	if !ok {
		list = []any{v}
	}
	out := make([]bson.D, 0, len(list))
	for _, e := range list {
		d, err := mongoDoc(e, what)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// mongoPlain turns a stored value into plain JSON values: ids as their hex
// text, dates as ISO text, numbers as numbers.
func mongoPlain(v any) any {
	switch x := v.(type) {
	case bson.D:
		m := make(map[string]any, len(x))
		for _, e := range x {
			m[e.Key] = mongoPlain(e.Value)
		}
		return m
	case bson.M:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = mongoPlain(e)
		}
		return m
	case bson.A:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = mongoPlain(e)
		}
		return out
	case bson.ObjectID:
		return x.Hex()
	case bson.DateTime:
		return x.Time().UTC().Format(time.RFC3339Nano)
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case bson.Decimal128:
		return x.String()
	case bson.Binary:
		return fmt.Sprintf("(%d bytes)", len(x.Data))
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case bson.Null:
		return nil
	}
	return v
}

func mongoRun() nodes.Node {
	show := func(ops ...string) map[string][]string { return map[string][]string{"operation": ops} }
	return define(nodes.Descriptor{
		Type: "mongodb.run", DisplayName: "MongoDB: read or write", Category: "data", Layer: "data", Product: "MongoDB", Brand: "mongodb", Icon: "database",
		Risk: nodes.RiskWrite, Credentials: []string{"mongodb"},
		RiskBy:      &nodes.RiskBy{Param: "operation", Values: mongoRisk},
		Description: "Finds, adds, changes or deletes documents of a collection on your MongoDB server.",
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Do", Type: nodes.TOptions, Default: "find", NoExpr: true, Options: []nodes.Option{
				{Value: "find", Label: "Find documents"}, {Value: "count", Label: "Count documents"}, {Value: "insert", Label: "Add documents"},
				{Value: "update", Label: "Change documents"}, {Value: "delete", Label: "Delete documents"}, {Value: "aggregate", Label: "Run a pipeline"}}},
			{Name: "collection", Label: "Collection", Type: nodes.TString, Required: true},
			{Name: "filter", Label: "Filter", Type: nodes.TJSON, ShowIf: show("find", "count", "update", "delete"), Placeholder: `{"status": "paid"}`,
				Description: "Which documents; empty means all of them."},
			{Name: "sort", Label: "Order", Type: nodes.TJSON, ShowIf: show("find"), Placeholder: `{"createdAt": -1}`},
			{Name: "limit", Label: "At most", Type: nodes.TNumber, Default: 50, ShowIf: show("find")},
			{Name: "documents", Label: "Documents", Type: nodes.TJSON, ShowIf: show("insert"), Description: "One object or a list of objects."},
			{Name: "update", Label: "Change", Type: nodes.TJSON, ShowIf: show("update"), Placeholder: `{"$set": {"status": "sent"}}`,
				Description: "An object of fields to set, or MongoDB update operators."},
			{Name: "many", Advanced: true, Label: "Every document that matches", Type: nodes.TBoolean, Default: false, ShowIf: show("update", "delete"),
				Description: "Off changes or deletes only the first one."},
			{Name: "upsert", Advanced: true, Label: "Add it when nothing matches", Type: nodes.TBoolean, Default: false, ShowIf: show("update")},
			{Name: "pipeline", Label: "Pipeline", Type: nodes.TJSON, ShowIf: show("aggregate"), Placeholder: `[{"$group": {"_id": "$status", "n": {"$sum": 1}}}]`},
		},
		AgentHints: `Needs a credential of type mongodb. Runs once per item. JSON settings accept extended JSON ({"_id":{"$oid":"..."}}, {"$date":"..."}). ` +
			`Output: find and aggregate give one item per document (_id as hex text, dates as ISO text); count {count}; insert {inserted, ids:[...]}; ` +
			`update {matched, modified, upsertedId}; delete {deleted}. An update without operators sets the given fields. A delete with an empty filter is refused. ` +
			`Example: {"operation":"find","collection":"orders","filter":{"status":"paid"},"sort":{"createdAt":-1},"limit":10}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if err != nil {
			return nil, err
		}
		if cred == nil {
			return nil, errors.New("choose a MongoDB connection")
		}
		uri := credString(cred, "uri")
		if !strings.HasPrefix(uri, "mongodb://") && !strings.HasPrefix(uri, "mongodb+srv://") {
			return nil, errors.New("the connection's address must start with mongodb:// or mongodb+srv://")
		}
		op := str(c.Raw("operation"))
		if c.Check() && mongoRisk[op] != nodes.RiskRead {
			return nodes.Main([]domain.Item{{"wouldRun": op}}), nil
		}
		opts := options.Client().ApplyURI(uri).SetDialer(mongoDialer(c.Dial)).
			SetServerSelectionTimeout(15 * time.Second).SetConnectTimeout(15 * time.Second).SetMaxPoolSize(2)
		client, err := mongo.Connect(opts)
		if err != nil {
			return nil, err
		}
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = client.Disconnect(ctx)
		}()
		dbName := credString(cred, "database")
		if dbName == "" {
			return nil, errors.New("the connection has no database name")
		}
		db := client.Database(dbName)
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			ctx, cancel := context.WithTimeout(c.Ctx(), time.Minute)
			defer cancel()
			name, err := c.String("collection", i)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(name) == "" {
				return nil, errors.New("give the collection")
			}
			return mongoDo(ctx, db.Collection(strings.TrimSpace(name)), c, op, i)
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func mongoDo(ctx context.Context, col *mongo.Collection, c redisParams, op string, i int) ([]domain.Item, error) {
	doc := func(name, what string) (bson.D, error) {
		v, err := c.Param(name, i)
		if err != nil {
			return nil, err
		}
		return mongoDoc(v, what)
	}
	all := func(cur *mongo.Cursor, err error) ([]domain.Item, error) {
		if err != nil {
			return nil, err
		}
		var docs []bson.D
		if err := cur.All(ctx, &docs); err != nil {
			return nil, err
		}
		out := make([]domain.Item, len(docs))
		for k, d := range docs {
			out[k] = mongoPlain(d).(map[string]any)
		}
		return out, nil
	}
	many, _ := c.Bool("many", i)
	switch op {
	case "find":
		filter, err := doc("filter", "the filter")
		if err != nil {
			return nil, err
		}
		sort, err := doc("sort", "the order")
		if err != nil {
			return nil, err
		}
		limit, _ := c.Number("limit", i)
		if limit <= 0 || limit > 10000 {
			limit = 50
		}
		return all(col.Find(ctx, filter, options.Find().SetSort(sort).SetLimit(int64(limit))))
	case "count":
		filter, err := doc("filter", "the filter")
		if err != nil {
			return nil, err
		}
		n, err := col.CountDocuments(ctx, filter)
		if err != nil {
			return nil, err
		}
		return []domain.Item{{"count": float64(n)}}, nil
	case "insert":
		v, err := c.Param("documents", i)
		if err != nil {
			return nil, err
		}
		docs, err := mongoList(v, "the documents")
		if err != nil {
			return nil, err
		}
		if len(docs) == 0 {
			return nil, errors.New("give at least one document")
		}
		res, err := col.InsertMany(ctx, docs)
		if err != nil {
			return nil, err
		}
		ids := make([]any, len(res.InsertedIDs))
		for k, id := range res.InsertedIDs {
			ids[k] = mongoPlain(id)
		}
		return []domain.Item{{"inserted": float64(len(ids)), "ids": ids}}, nil
	case "update":
		filter, err := doc("filter", "the filter")
		if err != nil {
			return nil, err
		}
		change, err := doc("update", "the change")
		if err != nil {
			return nil, err
		}
		if len(change) == 0 {
			return nil, errors.New("say what to change")
		}
		if !strings.HasPrefix(change[0].Key, "$") {
			change = bson.D{{Key: "$set", Value: change}}
		}
		upsert, _ := c.Bool("upsert", i)
		var res *mongo.UpdateResult
		if many {
			res, err = col.UpdateMany(ctx, filter, change, options.UpdateMany().SetUpsert(upsert))
		} else {
			res, err = col.UpdateOne(ctx, filter, change, options.UpdateOne().SetUpsert(upsert))
		}
		if err != nil {
			return nil, err
		}
		return []domain.Item{{"matched": float64(res.MatchedCount), "modified": float64(res.ModifiedCount), "upsertedId": mongoPlain(res.UpsertedID)}}, nil
	case "delete":
		filter, err := doc("filter", "the filter")
		if err != nil {
			return nil, err
		}
		if len(filter) == 0 {
			return nil, errors.New("a delete needs a filter: an empty one would delete the whole collection")
		}
		var res *mongo.DeleteResult
		if many {
			res, err = col.DeleteMany(ctx, filter)
		} else {
			res, err = col.DeleteOne(ctx, filter)
		}
		if err != nil {
			return nil, err
		}
		return []domain.Item{{"deleted": float64(res.DeletedCount)}}, nil
	case "aggregate":
		v, err := c.Param("pipeline", i)
		if err != nil {
			return nil, err
		}
		stages, err := mongoList(v, "the pipeline")
		if err != nil {
			return nil, err
		}
		return all(col.Aggregate(ctx, stages))
	}
	return nil, fmt.Errorf("unknown operation %q", op)
}
