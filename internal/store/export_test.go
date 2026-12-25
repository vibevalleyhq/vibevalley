package store

import "vibevalley.dev/vibevalley/pkg/db"

// ExportDatabasePool exposes the underlying SQL pool solely for package tests.
func ExportDatabasePool(d *Database) *db.SqlPool {
	return d.rawPool()
}

// ExportStorePool exposes the underlying SQL pool solely for package tests.
func ExportStorePool(s *Store) *db.SqlPool {
	return s.Database.rawPool()
}

// ExportExpectedFullSchema exposes canonical table descriptors solely for package tests.
func ExportExpectedFullSchema() []db.ExpectedTable {
	return expectedFullSchema()
}

// ExportSchemaMismatch extracts the underlying SchemaMismatchReport solely for package tests.
func ExportSchemaMismatch(err error) *db.SchemaMismatchReport {
	return schemaMismatch(err)
}
