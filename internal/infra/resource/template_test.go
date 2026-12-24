package resource

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readTemplate(t *testing.T, name string) Template {
	t.Helper()
	b, err := os.ReadFile("../../../templates/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := ParseTemplate(b)
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

// Every template of the repository is one the server takes.
func TestTemplatesOfTheRepository(t *testing.T) {
	files, _ := filepath.Glob("../../../templates/*.yaml")
	if len(files) < 5 {
		t.Fatalf("templates: %v", files)
	}
	for _, f := range files {
		tpl := readTemplate(t, strings.TrimSuffix(filepath.Base(f), ".yaml"))
		if len(tpl.Secret) > 0 && tpl.Container["login"] == nil {
			t.Errorf("%s makes a password and does not say how to open it", tpl.Name)
		}
	}
}

func TestTemplateFillsIn(t *testing.T) {
	spec, err := readTemplate(t, "postgres").Fill("shop-db", nil)
	if err != nil {
		t.Fatal(err)
	}
	var cs ContainerSpec
	if err := DecodeSpec(Object{Kind: "container", Name: "shop-db", Spec: spec}, &cs); err != nil {
		t.Fatal(err)
	}
	if cs.Env["POSTGRES_DB"].Value != "shop_db" || cs.Env["POSTGRES_PASSWORD"].Secret != "shop-db" || cs.Login.Database != "shop_db" || cs.Port[0].Port != 5432 {
		t.Fatalf("filled: %+v", cs)
	}

	blog := readTemplate(t, "wordpress")
	db := Reached{Host: "db", Port: 3306, Login: Login{Type: "mysql", User: "app", Database: "db", Secret: "db", Key: "password"}}
	spec, err = blog.Fill("blog", map[string]Reached{"database": db})
	if err != nil || spec["env"].(map[string]any)["WORDPRESS_DB_HOST"] != "db:3306" {
		t.Fatalf("filled: %v %v", spec, err)
	}
	other := db
	other.Type = "postgres"
	for what, with := range map[string]map[string]Reached{
		"asks for database":     nil,
		"is of the type":        {"database": other},
		"does not ask for mail": {"database": db, "mail": db},
	} {
		if _, err := blog.Fill("blog", with); err == nil || !strings.Contains(err.Error(), what) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestTemplatesAreChecked(t *testing.T) {
	const head = "template: x\ntitle: X\nhelp: h\n"
	for what, file := range map[string]string{
		"title and its help":      "template: x\ncontainer: {image: a}",
		"template":                "template: Not A Name\ntitle: X\nhelp: h",
		"not found in type":       head + "more: 1",
		"image is missing":        head + "container: {port: 80}",
		"for the person who uses": head + "container: {image: a, publish: 80}",
		"nothing":                 head + "container: {image: a, colour: red}",
		"no ${host}":              head + "container: {image: \"${host}\"}",
		"no ${db.colour}":         head + "with: {db: {help: h, login: [mysql]}}\ncontainer: {image: \"${db.colour}\"}",
		"with.db says":            head + "with: {db: {help: h}}\ncontainer: {image: a}",
		"type is one of":          head + "container: {image: a, login: {type: fax}}",
		"key together":            head + "container: {image: a, login: {type: mysql, secret: s}}",
		"one template":            head + "container: {image: a}\n---\ntemplate: y",
	} {
		_, err := ParseTemplate([]byte(file))
		if err == nil || (what != "nothing" && !strings.Contains(err.Error(), what)) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestConnectionOfALogin(t *testing.T) {
	r := Reached{Host: "db", Port: 27017, Login: Login{Type: "mongodb", User: "root", Database: "shop"}}
	if got := r.Connection("p@ss")["uri"]; got != "mongodb://root:p%40ss@db:27017/?authSource=admin" {
		t.Errorf("mongodb: %v", got)
	}
	r.Type = "redis"
	if got := r.Connection("p"); got["password"] != "p" || got["host"] != "db" {
		t.Errorf("redis: %v", got)
	}
	r.Type = "postgres"
	if got := r.Connection("p"); got["insecure"] != true || got["user"] != "root" || got["port"] != "27017" {
		t.Errorf("postgres: %v", got)
	}
}
