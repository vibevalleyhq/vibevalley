//go:build !team

package store

func pgServerMigrationSQLs() map[string]string  { return nil }
func pgDurableMigrationSQLs() map[string]string { return nil }
func pgTrgmIndexSQLs() []string                 { return nil }
