package config

import "strings"

// Workflow holds the settings of durable workflows.
type Workflow struct {
	// Store is where workflow runs are kept, from WORKFLOW_STORE: database,
	// memory, or a store that a package added. Empty means memory in tests
	// and database otherwise.
	Store string
	// Connection names the database store's connection in
	// [Database.Connections], from DB_WORKFLOW_CONNECTION. Empty means the
	// default database.
	Connection string
}

func workflowFromEnv(env *Env) Workflow {
	return Workflow{
		Store:      strings.ToLower(env.String("WORKFLOW_STORE", "")),
		Connection: env.String("DB_WORKFLOW_CONNECTION", ""),
	}
}
