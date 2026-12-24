package store

import (
	"context"
	"strings"
)

// exactTimes makes the times MySQL and MariaDB keep as exact as the other
// databases' (microseconds): their DATETIME drops the fraction, and what
// happens in one second would have no order. It runs after the migrations,
// so tables made later are covered too, and changes only what still lacks it.
func (s *Store) exactTimes(ctx context.Context) error {
	if s.driver != "mysql" {
		return nil
	}
	var cols []struct {
		Tab, Col, Nullable string
	}
	if err := s.db.NewRaw("SELECT table_name AS tab, column_name AS col, is_nullable AS nullable FROM information_schema.columns "+
		"WHERE table_schema = DATABASE() AND data_type = 'datetime' AND datetime_precision = 0 AND table_name NOT LIKE 'bun\\_%' "+
		"ORDER BY table_name, ordinal_position").Scan(ctx, &cols); err != nil {
		return err
	}
	changes, order := map[string][]string{}, []string{}
	for _, c := range cols {
		if changes[c.Tab] == nil {
			order = append(order, c.Tab)
		}
		null := " NOT NULL"
		if c.Nullable == "YES" {
			null = " NULL"
		}
		changes[c.Tab] = append(changes[c.Tab], "MODIFY `"+c.Col+"` DATETIME(6)"+null)
	}
	for _, t := range order {
		if _, err := s.db.ExecContext(ctx, "ALTER TABLE `"+t+"` "+strings.Join(changes[t], ", ")); err != nil {
			return err
		}
	}
	return nil
}
