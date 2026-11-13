package db

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// A TableInfo is a table that [SchemaBuilder.Tables] found.
type TableInfo struct {
	Name string
	// Schema is the PostgreSQL schema or the MySQL database the table is
	// in, or main on SQLite.
	Schema string
}

// A ViewInfo is a view that [SchemaBuilder.Views] found.
type ViewInfo struct {
	Name   string
	Schema string
	// Definition is the query the view runs, as the database reports it.
	// SQLite reports the whole create view statement.
	Definition string
}

// A ColumnInfo is a column that [SchemaBuilder.Columns] found.
type ColumnInfo struct {
	Name string
	// Type is the column's type as the database names it, such as
	// character varying(255) on PostgreSQL and varchar(255) on MySQL.
	Type     string
	Nullable bool
	// Default is the column's default as SQL, or nil for none.
	Default *string
	// AutoIncrement reports whether the database numbers the column's
	// values.
	AutoIncrement bool
	// Comment is the column's comment, or "".
	Comment string
}

// An IndexInfo is an index or a primary key that [SchemaBuilder.Indexes] found.
type IndexInfo struct {
	// Name is the index's name. A SQLite table whose primary key is its
	// integer primary key column has a primary key named primary.
	Name string
	// Columns are the indexed columns in order. An index on expressions,
	// such as a PostgreSQL full-text index, has none.
	Columns []string
	Unique  bool
	Primary bool
}

// A ForeignKeyInfo is a foreign key that [SchemaBuilder.ForeignKeys] found.
type ForeignKeyInfo struct {
	// Name is the constraint's name, or "" on SQLite, which doesn't keep
	// one.
	Name    string
	Columns []string
	// ForeignSchema is the schema or database of the table the key
	// references, or main on SQLite.
	ForeignSchema  string
	ForeignTable   string
	ForeignColumns []string
	// OnUpdate and OnDelete are what happens to a row when the row it
	// references changes its key or is deleted: no action, restrict,
	// cascade, set null, or set default.
	OnUpdate string
	OnDelete string
}

// A TypeInfo is a type that [SchemaBuilder.Types] found.
type TypeInfo struct {
	Name   string
	Schema string
	// Kind is base, composite, domain, enum, range, or multirange.
	Kind string
}

// Tables returns the database's tables, by name. On PostgreSQL they're the
// tables in the schemas of the search path.
func (s *SchemaBuilder) Tables(ctx context.Context) ([]TableInfo, error) {
	query := map[Dialect]string{
		Postgres: `select c.relname as name, n.nspname as schema from pg_class c join pg_namespace n on n.oid = c.relnamespace
			where c.relkind in ('r', 'p') and n.nspname = any(current_schemas(false)) order by n.nspname, c.relname`,
		MySQL: "select table_name as `name`, table_schema as `schema` from information_schema.tables " +
			"where table_schema = database() and table_type in ('BASE TABLE', 'SYSTEM VERSIONED') order by table_name",
		SQLite: `select name, schema from pragma_table_list where schema = 'main' and type in ('table', 'virtual')
			and name not like 'sqlite\_%' escape '\' order by name`,
	}[s.dialect()]

	var tables []TableInfo
	err := s.db.Select(ctx, &tables, query)

	return tables, err
}

// Views returns the database's views, by name.
func (s *SchemaBuilder) Views(ctx context.Context) ([]ViewInfo, error) {
	query := map[Dialect]string{
		Postgres: `select viewname as name, schemaname as schema, definition from pg_views
			where schemaname = any(current_schemas(false)) order by schemaname, viewname`,
		MySQL: "select table_name as `name`, table_schema as `schema`, view_definition as `definition` " +
			"from information_schema.views where table_schema = database() order by table_name",
		SQLite: "select name, 'main' as schema, sql as definition from sqlite_master where type = 'view' order by name",
	}[s.dialect()]

	var views []ViewInfo
	err := s.db.Select(ctx, &views, query)

	return views, err
}

// Types returns the user-defined types of a PostgreSQL database, such as
// its enums and domains, by name. Other databases have none, and return an
// error.
func (s *SchemaBuilder) Types(ctx context.Context) ([]TypeInfo, error) {
	if s.db.dialect != Postgres {
		return nil, errors.New("db: only PostgreSQL has user-defined types")
	}

	var types []TypeInfo
	err := s.db.Select(ctx, &types, `select t.typname as name, n.nspname as schema,
		case t.typtype when 'b' then 'base' when 'c' then 'composite' when 'd' then 'domain' when 'e' then 'enum' when 'r' then 'range' else 'multirange' end as kind
		from pg_type t join pg_namespace n on n.oid = t.typnamespace left join pg_class c on c.oid = t.typrelid
		where (t.typrelid = 0 or c.relkind = 'c') and t.typtype <> 'p'
		and not (t.typinput = 'array_in'::regproc and t.typoutput = 'array_out'::regproc)
		and not exists (select 1 from pg_depend d where d.objid = t.oid and d.deptype = 'e')
		and n.nspname = any(current_schemas(false)) order by n.nspname, t.typname`)

	return types, err
}

// Columns returns the table's columns, in the table's order.
func (s *SchemaBuilder) Columns(ctx context.Context, table string) ([]ColumnInfo, error) {
	var columns []ColumnInfo
	var err error
	switch s.dialect() {
	case Postgres:
		err = s.db.Select(ctx, &columns, `select a.attname as name, format_type(a.atttypid, a.atttypmod) as type,
			not a.attnotnull as nullable, case when a.attgenerated = '' then pg_get_expr(d.adbin, d.adrelid) end as default,
			(a.attidentity <> '' or coalesce(pg_get_expr(d.adbin, d.adrelid) like 'nextval(%', false)) as auto_increment,
			coalesce(col_description(a.attrelid, a.attnum), '') as comment
			from pg_attribute a left join pg_attrdef d on d.adrelid = a.attrelid and d.adnum = a.attnum
			where a.attrelid = to_regclass(?) and a.attnum > 0 and not a.attisdropped order by a.attnum`, s.db.quote(table))
	case MySQL:
		err = s.db.Select(ctx, &columns, "select column_name as `name`, column_type as `type`, (is_nullable = 'YES') as `nullable`, "+
			"column_default as `default`, (extra like '%auto_increment%') as `auto_increment`, column_comment as `comment` "+
			"from information_schema.columns where table_schema = database() and table_name = ? order by ordinal_position", table)
	default:
		err = s.db.Select(ctx, &columns, `select name, type, ("notnull" = 0) as nullable, dflt_value as "default",
			(pk = 1 and lower(type) = 'integer' and (select sql from sqlite_master where type = 'table' and name = ? collate nocase) like '%autoincrement%') as auto_increment,
			'' as comment from pragma_table_xinfo(?) where hidden <> 1 order by cid`, table, table)
	}

	return columns, err
}

// Indexes returns the table's indexes and its primary key, by name.
func (s *SchemaBuilder) Indexes(ctx context.Context, table string) ([]IndexInfo, error) {
	var rows []struct {
		Name    string
		Columns string
		Unique  bool
		Primary bool
	}
	var err error
	switch s.dialect() {
	case Postgres:
		err = s.db.Select(ctx, &rows, `select ic.relname as name, coalesce((select string_agg(a.attname, ',' order by k.position)
			from unnest(i.indkey::int2[]) with ordinality as k(attnum, position)
			join pg_attribute a on a.attrelid = i.indrelid and a.attnum = k.attnum), '') as columns,
			i.indisunique as unique, i.indisprimary as primary
			from pg_index i join pg_class ic on ic.oid = i.indexrelid where i.indrelid = to_regclass(?) order by ic.relname`, s.db.quote(table))
	case MySQL:
		err = s.db.Select(ctx, &rows, "select index_name as `name`, group_concat(column_name order by seq_in_index separator ',') as `columns`, "+
			"(min(non_unique) = 0) as `unique`, (index_name = 'PRIMARY') as `primary` from information_schema.statistics "+
			"where table_schema = database() and table_name = ? group by index_name order by index_name", table)
	default:
		err = s.db.Select(ctx, &rows, `select l.name as name, coalesce((select group_concat(name, ',') from
			(select name from pragma_index_info(l.name) order by seqno)), '') as columns, l."unique" as "unique", (l.origin = 'pk') as "primary"
			from pragma_index_list(?) l order by l.name`, table)
	}
	if err != nil {
		return nil, err
	}

	indexes := make([]IndexInfo, len(rows))
	for i, row := range rows {
		indexes[i] = IndexInfo{Name: row.Name, Columns: splitList(row.Columns), Unique: row.Unique, Primary: row.Primary}
	}

	// A SQLite table's integer primary key is its rowid, which has no index.
	if s.db.dialect == SQLite && !slices.ContainsFunc(indexes, func(index IndexInfo) bool { return index.Primary }) {
		var key []string
		if err := s.db.Select(ctx, &key, "select name from pragma_table_xinfo(?) where pk > 0 order by pk", table); err != nil {
			return nil, err
		}
		if len(key) > 0 {
			indexes = append(indexes, IndexInfo{Name: "primary", Columns: key, Unique: true, Primary: true})
		}
	}

	return indexes, nil
}

func splitList(list string) []string {
	if list == "" {
		return nil
	}

	return strings.Split(list, ",")
}

// HasIndex reports whether the table has an index with the name, or on the
// columns in order:
//
//	db.Schema(ctx).HasIndex(ctx, "users", "users_email_unique")
//	db.Schema(ctx).HasIndex(ctx, "users", "team_id", "created_at")
func (s *SchemaBuilder) HasIndex(ctx context.Context, table string, nameOrColumns ...string) (bool, error) {
	return s.hasIndex(ctx, table, nameOrColumns, false)
}

// HasUnique reports whether the table has a unique index with the name, or
// on the columns in order, as [SchemaBuilder.HasIndex] does.
func (s *SchemaBuilder) HasUnique(ctx context.Context, table string, nameOrColumns ...string) (bool, error) {
	return s.hasIndex(ctx, table, nameOrColumns, true)
}

func (s *SchemaBuilder) hasIndex(ctx context.Context, table string, nameOrColumns []string, unique bool) (bool, error) {
	indexes, err := s.Indexes(ctx, table)
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(indexes, func(index IndexInfo) bool {
		named := len(nameOrColumns) == 1 && strings.EqualFold(index.Name, nameOrColumns[0])
		return (named || slices.Equal(index.Columns, nameOrColumns)) && (index.Unique || !unique)
	}), nil
}

// ForeignKeys returns the table's foreign keys.
func (s *SchemaBuilder) ForeignKeys(ctx context.Context, table string) ([]ForeignKeyInfo, error) {
	var rows []struct {
		Name           string
		Columns        string
		ForeignSchema  string
		ForeignTable   string
		ForeignColumns string
		OnUpdate       string
		OnDelete       string
	}
	var err error
	switch s.dialect() {
	case Postgres:
		action := func(column string) string {
			return "case " + column + " when 'r' then 'restrict' when 'c' then 'cascade' when 'n' then 'set null' when 'd' then 'set default' else 'no action' end"
		}
		err = s.db.Select(ctx, &rows, `select c.conname as name, string_agg(la.attname, ',' order by k.ord) as columns,
			fn.nspname as foreign_schema, fc.relname as foreign_table, string_agg(fa.attname, ',' order by k.ord) as foreign_columns,
			`+action("c.confupdtype")+` as on_update, `+action("c.confdeltype")+` as on_delete
			from pg_constraint c join pg_class fc on fc.oid = c.confrelid join pg_namespace fn on fn.oid = fc.relnamespace
			join lateral unnest(c.conkey) with ordinality as k(num, ord) on true
			join pg_attribute la on la.attrelid = c.conrelid and la.attnum = k.num
			join pg_attribute fa on fa.attrelid = c.confrelid and fa.attnum = c.confkey[k.ord]
			where c.contype = 'f' and c.conrelid = to_regclass(?)
			group by c.conname, fn.nspname, fc.relname, c.confupdtype, c.confdeltype order by c.conname`, s.db.quote(table))
	case MySQL:
		err = s.db.Select(ctx, &rows, "select kc.constraint_name as `name`, "+
			"group_concat(kc.column_name order by kc.ordinal_position separator ',') as `columns`, "+
			"kc.referenced_table_schema as `foreign_schema`, kc.referenced_table_name as `foreign_table`, "+
			"group_concat(kc.referenced_column_name order by kc.ordinal_position separator ',') as `foreign_columns`, "+
			"lower(rc.update_rule) as `on_update`, lower(rc.delete_rule) as `on_delete` "+
			"from information_schema.key_column_usage kc join information_schema.referential_constraints rc "+
			"on rc.constraint_schema = kc.constraint_schema and rc.constraint_name = kc.constraint_name "+
			"where kc.table_schema = database() and kc.table_name = ? and kc.referenced_table_name is not null "+
			"group by kc.constraint_name, kc.referenced_table_schema, kc.referenced_table_name, rc.update_rule, rc.delete_rule "+
			"order by kc.constraint_name", table)
	default:
		// SQLite numbers a table's foreign keys from the last one declared.
		err = s.db.Select(ctx, &rows, `select '' as name, group_concat("from", ',') as columns, 'main' as foreign_schema,
			"table" as foreign_table, group_concat("to", ',') as foreign_columns, lower(on_update) as on_update, lower(on_delete) as on_delete
			from (select * from pragma_foreign_key_list(?) order by id desc, seq)
			group by id, "table", on_update, on_delete order by id desc`, table)
	}
	if err != nil {
		return nil, err
	}

	keys := make([]ForeignKeyInfo, len(rows))
	for i, row := range rows {
		keys[i] = ForeignKeyInfo{
			Name: row.Name, Columns: splitList(row.Columns),
			ForeignSchema: row.ForeignSchema, ForeignTable: row.ForeignTable, ForeignColumns: splitList(row.ForeignColumns),
			OnUpdate: row.OnUpdate, OnDelete: row.OnDelete,
		}
	}

	return keys, nil
}
