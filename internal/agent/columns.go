package agent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"capivaraflow/internal/userdata"
)

// columnTypes are other names models give the types of a column.
var columnTypes = map[string]userdata.ColumnType{
	"": userdata.Text, "string": userdata.Text, "str": userdata.Text, "varchar": userdata.Text, "char": userdata.Text, "longtext": userdata.Text,
	"email": userdata.Text, "url": userdata.Text, "phone": userdata.Text, "uuid": userdata.Text, "enum": userdata.Text, "select": userdata.Text, "time": userdata.Text,
	"int": userdata.Number, "integer": userdata.Number, "bigint": userdata.Number, "float": userdata.Number, "double": userdata.Number, "real": userdata.Number,
	"decimal": userdata.Number, "numeric": userdata.Number, "currency": userdata.Number, "money": userdata.Number, "percent": userdata.Number,
	"bool": userdata.Boolean, "checkbox": userdata.Boolean,
	"datetime": userdata.Date, "timestamp": userdata.Date, "timestamptz": userdata.Date,
	"object": userdata.JSON, "array": userdata.JSON, "list": userdata.JSON, "jsonb": userdata.JSON,
}

// readColumns reads the columns of a new table as models write them: objects
// with a name and a type, plain names, or a name for each type. The names
// become ones a table can have ("Valor total" is valor_total).
func readColumns(raw any) ([]userdata.Column, error) {
	type written struct {
		Name  string `json:"name"`
		Type  string `json:"type"`
		Other string `json:"column"`
	}
	var list []written
	switch x := raw.(type) {
	case []any:
		for i, e := range x {
			if name, ok := e.(string); ok {
				name, typ, _ := strings.Cut(name, ":")
				list = append(list, written{Name: name, Type: typ})
				continue
			}
			var w written
			b, _ := json.Marshal(e)
			if err := json.Unmarshal(b, &w); err != nil || w.Name == "" && w.Other == "" {
				return nil, fmt.Errorf(`columns[%d] is %s; write {"name": "customer", "type": "text"}`, i, preview(e))
			}
			if w.Name == "" {
				w.Name = w.Other
			}
			list = append(list, w)
		}
	case map[string]any: // {"customer": "text", "amount": "number"}
		for name, typ := range x {
			text, ok := typ.(string)
			if !ok {
				return nil, fmt.Errorf(`columns is a list, such as [{"name": "customer", "type": "text"}, {"name": "amount", "type": "number"}]`)
			}
			list = append(list, written{Name: name, Type: text})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	}
	if len(list) == 0 {
		return nil, fmt.Errorf(`columns are required: a list such as [{"name": "customer", "type": "text"}, {"name": "amount", "type": "number"}]`)
	}
	cols := make([]userdata.Column, 0, len(list))
	for _, w := range list {
		c := userdata.Column{Name: strings.TrimSpace(w.Name), Type: userdata.ColumnType(strings.ToLower(strings.TrimSpace(w.Type)))}
		if userdata.ValidName(c.Name) != nil {
			c.Name = userdata.Slug(c.Name)
		}
		if t, ok := columnTypes[string(c.Type)]; ok {
			c.Type = t
		}
		cols = append(cols, c)
	}
	return cols, nil
}
