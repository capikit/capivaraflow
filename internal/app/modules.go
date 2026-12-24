package app

import (
	"context"
	"encoding/json"
	"errors"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// officialSetting holds, as JSON, which official modules were installed
// (true) or left in the list (false).
const officialSetting = "modules.official"

// moduleChoices keeps the installed official modules with the settings.
type moduleChoices struct{ st *store.Store }

func (c moduleChoices) Load() (map[string]bool, error) {
	v, err := c.st.Setting(context.Background(), officialSetting)
	if errors.Is(err, domain.ErrNotFound) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	return out, json.Unmarshal([]byte(v), &out)
}

func (c moduleChoices) Save(m map[string]bool) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.st.SetSetting(context.Background(), officialSetting, string(b))
}

func (c moduleChoices) Used() (map[string]int, error) {
	return c.st.TypesInUse(context.Background())
}
