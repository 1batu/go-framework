package config

import "strings"

// Features holds the settings of feature flags.
type Features struct {
	// Store is where feature values are kept, from FEATURE_STORE: database,
	// memory, or a store that a package added. Empty means database when the application has a database,
	// and memory otherwise.
	Store string
	// Connection names the database store's connection in
	// [Database.Connections], from DB_FEATURE_CONNECTION. Empty means the
	// default database.
	Connection string
	// Table is the database store's table, from DB_FEATURE_TABLE.
	Table string
}

func featuresFromEnv(env *Env) Features {
	return Features{
		Store:      strings.ToLower(env.String("FEATURE_STORE", "")),
		Connection: env.String("DB_FEATURE_CONNECTION", ""),
		Table:      env.String("DB_FEATURE_TABLE", "features"),
	}
}
