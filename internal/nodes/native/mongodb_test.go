package native

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestMongoValues(t *testing.T) {
	d, err := mongoDoc(`{"_id": {"$oid": "65a000000000000000000001"}, "n": 2, "when": {"$date": "2027-01-04T10:00:00Z"}}`, "the filter")
	if err != nil || len(d) != 3 {
		t.Fatal(d, err)
	}
	if _, ok := d[0].Value.(bson.ObjectID); !ok {
		t.Errorf("_id is %T", d[0].Value)
	}
	want := map[string]any{"_id": "65a000000000000000000001", "n": float64(2), "when": "2027-01-04T10:00:00Z"}
	if got := mongoPlain(d); !reflect.DeepEqual(got, want) {
		t.Errorf("plain = %v", got)
	}
	if d, err := mongoDoc(map[string]any{"a": []any{float64(1)}}, "x"); err != nil || len(d) != 1 {
		t.Errorf("object: %v %v", d, err)
	}
	if d, err := mongoDoc("", "x"); err != nil || len(d) != 0 {
		t.Errorf("empty: %v %v", d, err)
	}
	for _, bad := range []any{"[1]", "nope", float64(3)} {
		if _, err := mongoDoc(bad, "x"); err == nil {
			t.Errorf("%v passed as a document", bad)
		}
	}
	if l, err := mongoList(`[{"a":1},{"b":2}]`, "x"); err != nil || len(l) != 2 {
		t.Errorf("list: %v %v", l, err)
	}
	if l, err := mongoList(map[string]any{"a": 1.0}, "x"); err != nil || len(l) != 1 {
		t.Errorf("one: %v %v", l, err)
	}
}

// Runs only with a MongoDB to talk to: MONGODB_TEST_URI=mongodb://127.0.0.1:27017.
func TestMongoOperations(t *testing.T) {
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetServerSelectionTimeout(5 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	defer client.Disconnect(ctx)
	col := client.Database("capivaraflow_test").Collection("orders")
	_ = col.Drop(ctx)
	defer col.Drop(ctx)
	do := func(op string, p fakeParams) []map[string]any {
		t.Helper()
		out, err := mongoDo(ctx, col, p, op, 0)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		res := make([]map[string]any, len(out))
		for i, it := range out {
			res[i] = it
		}
		return res
	}
	if got := do("insert", fakeParams{"documents": `[{"n":1,"status":"new"},{"n":2,"status":"new"},{"n":3,"status":"paid"}]`}); got[0]["inserted"] != float64(3) {
		t.Fatalf("insert = %v", got)
	}
	if got := do("find", fakeParams{"filter": map[string]any{"status": "new"}, "sort": `{"n":-1}`}); len(got) != 2 || got[0]["n"] != float64(2) || len(got[0]["_id"].(string)) != 24 {
		t.Fatalf("find = %v", got)
	}
	if got := do("update", fakeParams{"filter": `{"status":"new"}`, "update": `{"status":"sent"}`, "many": true}); got[0]["modified"] != float64(2) {
		t.Fatalf("update = %v", got)
	}
	if got := do("count", fakeParams{"filter": `{"status":"sent"}`}); got[0]["count"] != float64(2) {
		t.Fatalf("count = %v", got)
	}
	if got := do("aggregate", fakeParams{"pipeline": `[{"$group":{"_id":"$status","n":{"$sum":1}}},{"$sort":{"_id":1}}]`}); len(got) != 2 || got[1]["n"] != float64(2) {
		t.Fatalf("aggregate = %v", got)
	}
	if _, err := mongoDo(ctx, col, fakeParams{}, "delete", 0); err == nil {
		t.Fatal("a delete with no filter passed")
	}
	if got := do("delete", fakeParams{"filter": `{"status":"sent"}`}); got[0]["deleted"] != float64(1) {
		t.Fatalf("delete = %v", got)
	}
}
