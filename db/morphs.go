package db

// Morphs returns the models that the type columns of d's polymorphic
// relationships may name, which [DB.WithMorphs] sets. The model package
// reads them to find the model a type column names.
func (d *DB) Morphs() []any {
	return d.morphs
}

// WithMorphs returns a copy of d whose polymorphic relationships may refer
// to models, such as models.Post{}. The application gives its databases
// laravel.Options.Morphs this way.
func (d *DB) WithMorphs(models ...any) *DB {
	with := *d
	with.morphs = models

	return &with
}
