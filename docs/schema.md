# Database: schema builder

- [Introduction](#introduction)
- [Tables](#tables)
    - [Creating tables](#creating-tables)
    - [Changing tables](#changing-tables)
    - [Renaming and dropping tables](#renaming-and-dropping-tables)
    - [Table options](#table-options)
- [Columns](#columns)
    - [Column types](#column-types)
    - [Column modifiers](#column-modifiers)
    - [Defaults](#defaults)
    - [Generated columns](#generated-columns)
    - [Changing columns](#changing-columns)
    - [Renaming and dropping columns](#renaming-and-dropping-columns)
- [Indexes](#indexes)
    - [Creating indexes](#creating-indexes)
    - [Renaming and dropping indexes](#renaming-and-dropping-indexes)
- [Foreign keys](#foreign-keys)
    - [Turning foreign key checks off](#turning-foreign-key-checks-off)
- [Check constraints](#check-constraints)
- [Vector columns](#vector-columns)
- [Inspecting the schema](#inspecting-the-schema)

<a name="introduction"></a>
## Introduction

Each database spells `CREATE TABLE` and `ALTER TABLE` a little differently, so a table written in SQL for PostgreSQL may not run on the SQLite database on a teammate's laptop. The schema builder lets you describe a table once in Go, and Laravel writes the SQL for your database, so the same code runs on PostgreSQL, MySQL, MariaDB, and SQLite.

You'll use it in [migrations](migrations.md) most of the time. Call `Schema()` on the migration's transaction, and pass `Create` a function that describes the table:

```go
// database/migrations/2026_11_10_120000_create_posts_table.go
package migrations

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func createPostsTable(ctx context.Context, tx *db.DB) error {
	return tx.Schema().Create(ctx, "posts", func(table *db.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("title")
		table.String("slug").Unique()
		table.Text("body").Nullable()
		table.Timestamp("published_at").Nullable()
		table.Timestamps()

		table.Index("user_id", "published_at")
	})
}
```

The other examples on this page go in a migration function like this one, where `tx` is the migration's transaction. Each method of `Schema` runs its change when you call it and returns an error, so check each one:

```go
if err := tx.Schema().DropIfExists(ctx, "drafts"); err != nil {
	return err
}

return tx.Schema().Rename(ctx, "articles", "posts")
```

<a name="tables"></a>
## Tables

<a name="creating-tables"></a>
### Creating tables

`Create` takes the table's name and a function. The function receives a `*db.Blueprint` and adds the table's columns, indexes, and foreign keys to it:

```go
return tx.Schema().Create(ctx, "flights", func(table *db.Blueprint) {
	table.ID()
	table.String("name")
	table.String("airline")
	table.Timestamps()
})
```

<a name="changing-tables"></a>
### Changing tables

To change a table that already exists, call `Alter` with the same kind of function. `Alter` adds each column you define to the table, and methods such as `RenameColumn` and `DropColumn` change what the table already has:

```go
return tx.Schema().Alter(ctx, "users", func(table *db.Blueprint) {
	table.Integer("votes").Default(0)
	table.RenameColumn("bio", "about")
	table.DropColumn("legacy_flags")
})
```

SQLite can't make some changes in place, such as changing or dropping a column, or adding a foreign key. For those, Laravel rebuilds the table for you: it creates a new table with the change, copies the rows into it, and replaces the old table, along with its indexes and triggers. Make these changes in a [migration](migrations.md), which turns off SQLite's foreign key checks while the table is rebuilt, and checks every reference before it commits.

<a name="renaming-and-dropping-tables"></a>
### Renaming and dropping tables

`Rename` gives a table a new name, and `Drop` deletes it with its rows:

```go
if err := tx.Schema().Rename(ctx, "posts", "articles"); err != nil {
	return err
}

return tx.Schema().Drop(ctx, "articles")
```

`Drop` fails when the table doesn't exist, and `DropIfExists` doesn't. A renamed table's indexes and foreign keys keep the names they had, such as `posts_user_id_foreign`, so drop them by those names afterward.

<a name="table-options"></a>
### Table options

You may set these options in `Create`. MySQL and MariaDB use all of them, and other databases ignore the options they don't support:

| Method | Effect |
| --- | --- |
| `table.Temporary()` | Creates a temporary table, which only this database session sees |
| `table.Engine("InnoDB")` | Sets the MySQL and MariaDB storage engine |
| `table.Charset("utf8mb4")` | Sets the MySQL and MariaDB default character set |
| `table.Collation("utf8mb4_unicode_ci")` | Sets the MySQL and MariaDB default collation |
| `table.Comment("Blog posts")` | Adds a comment on PostgreSQL, MySQL, and MariaDB. It works in `Alter` too |

<a name="columns"></a>
## Columns

<a name="column-types"></a>
### Column types

Each column type is a blueprint method that takes the column's name:

| Method | Column |
| --- | --- |
| `ID()` | An auto-incrementing big integer primary key named `id` |
| `Increments`, `BigIncrements`, `MediumIncrements`, `SmallIncrements`, `TinyIncrements` | An auto-incrementing integer primary key of that size |
| `Integer`, `BigInteger`, `MediumInteger`, `SmallInteger`, `TinyInteger` | An integer of that size |
| `Float`, `Double` | A floating-point number |
| `Decimal(name, total, places)` | An exact decimal with `total` digits, `places` of them after the decimal point |
| `Boolean` | A boolean |
| `Char`, `String` | Text of up to 255 characters. Set another length with `.Length(n)` |
| `TinyText`, `Text`, `MediumText`, `LongText` | Longer text. Only MySQL and MariaDB distinguish the sizes |
| `Enum(name, "draft", "published")` | Text that must be one of the values |
| `Set(name, "parking", "wifi")` | Any number of the values, on MySQL and MariaDB |
| `JSON`, `JSONB` | A JSON document. Only PostgreSQL distinguishes `JSONB` |
| `Date`, `Time`, `TimeTZ`, `DateTime`, `DateTimeTZ`, `Timestamp`, `TimestampTZ` | Dates and times. Only PostgreSQL stores the time zone of the `TZ` types |
| `Timestamps()`, `TimestampsTZ()` | Nullable `created_at` and `updated_at` columns |
| `SoftDeletes()`, `SoftDeletesTZ()` | A nullable `deleted_at` column |
| `Year` | A year |
| `Binary` | Binary data |
| `UUID`, `ULID` | A UUID or ULID |
| `ForeignID`, `ForeignUUID`, `ForeignULID` | A key of another table, ready for [a foreign key](#foreign-keys) |
| `IPAddress`, `MACAddress` | A network address |
| `Geometry`, `Geography` | A spatial value. PostgreSQL needs the PostGIS extension |
| `Vector(name, dimensions)` | An embedding, on PostgreSQL with pgvector and on MariaDB 11.7 or later. See [Vector columns](#vector-columns) |
| `Morphs`, `UUIDMorphs`, `ULIDMorphs`, and their `Nullable` forms | `{name}_type` and `{name}_id` columns, with an index on both, for a row of any of several tables |
| `RememberToken()` | A nullable `remember_token` of 100 characters |

Each column reads into the same Go type on every database, in a struct field that a query scans into:

| Columns | Go type |
| --- | --- |
| `ID`, `ForeignID`, and the integers | `int64`, or a smaller integer such as `int32` |
| `Float`, `Double` | `float64` |
| `Decimal` | `string`, so no digits are lost |
| `Boolean` | `bool` |
| `Char`, `String`, the text types, `Enum`, `Set`, `UUID`, `ULID`, `IPAddress`, and `MACAddress` | `string` |
| `JSON`, `JSONB` | `string` or `[]byte` |
| `Date`, `DateTime`, `Timestamp`, and their `TZ` forms, and the columns of `Timestamps()` and `SoftDeletes()` | `time.Time` |
| `Time`, `TimeTZ` | `string` |
| `Year` | `int64` |
| `Binary` | `[]byte` |
| `Vector` | `db.Vector` |

A nullable column reads into a pointer to its type, such as `*string` or `*time.Time`, which is nil for NULL.

<a name="column-modifiers"></a>
### Column modifiers

Columns are `not null` unless you say otherwise. Modifiers chain onto a column to change it:

```go
return tx.Schema().Alter(ctx, "users", func(table *db.Blueprint) {
	table.String("nickname").Length(50).Nullable().Comment("Shown next to posts")
})
```

| Modifier | Effect |
| --- | --- |
| `.Nullable()` | Allows NULL |
| `.Default(value)` | Sets the value an insert gets when it doesn't set the column. See [Defaults](#defaults) |
| `.UseCurrent()` | Defaults a date or time column to the current time |
| `.UseCurrentOnUpdate()` | On MySQL and MariaDB, sets a timestamp to the current time whenever its row changes |
| `.StoredAs(expr)`, `.VirtualAs(expr)` | Generates the column. See [Generated columns](#generated-columns) |
| `.Unsigned()` | Makes a number unsigned on MySQL and MariaDB |
| `.AutoIncrement()` | Makes an integer auto-incrementing, which also makes it the primary key |
| `.StartingValue(1000)` | Sets the first value of an auto-incrementing column on PostgreSQL, MySQL, and MariaDB |
| `.Length(n)` | Sets the length of a `String`, `Char`, or `Binary` column |
| `.Precision(n)` | Sets the fractional digits of seconds a time column keeps, or the bits of a `Float` |
| `.Comment(text)` | Adds a comment on PostgreSQL, MySQL, and MariaDB |
| `.Charset(name)`, `.Collation(name)` | Sets a text column's character set on MySQL and MariaDB, or its collation |
| `.After(column)`, `.First()` | Places a new column on MySQL and MariaDB |
| `.Invisible()` | Leaves the column out of `select *` on MySQL and MariaDB |
| `.Primary()`, `.Unique()`, `.Index()` | Adds an index on the column. See [Indexes](#indexes) |

<a name="defaults"></a>
### Defaults

A default fills a column when an insert leaves it out. `.Default` takes a string, a number, a bool, or an expression from `db.Raw`. Laravel writes a string, number, or bool as a quoted literal for each database. It copies an expression into the SQL as you wrote it, so write one that runs on each of your databases:

```go
return tx.Schema().Create(ctx, "flights", func(table *db.Blueprint) {
	table.ID()
	table.String("status").Default("scheduled")
	table.Integer("seats").Default(180)
	table.Boolean("international").Default(false)
	table.JSON("movies").Default("[]")
	table.Date("booked_on").Default(db.Raw("(current_date)"))
	table.Timestamp("checked_at").UseCurrent()
})
```

MySQL needs an expression default in parentheses, as `(current_date)` is here. PostgreSQL and SQLite accept the parentheses too.

<a name="generated-columns"></a>
### Generated columns

A generated column computes its value from other columns. Pass the SQL expression to `StoredAs` or `VirtualAs`:

```go
return tx.Schema().Create(ctx, "line_items", func(table *db.Blueprint) {
	table.ID()
	table.Integer("price")
	table.Integer("quantity")
	table.Integer("total").StoredAs("price * quantity")
})
```

`StoredAs` computes the value when you write the row and stores it. `VirtualAs` computes it each time you read the column, and needs version 18 or later on PostgreSQL.

<a name="changing-columns"></a>
### Changing columns

To change an existing column, define it again in `Alter` and end with `.Change()`:

```go
return tx.Schema().Alter(ctx, "users", func(table *db.Blueprint) {
	table.String("name").Length(100).Nullable().Change()
})
```

The new definition replaces the old one, so list every modifier the column should keep. A nullable column that you don't mark `Nullable` again becomes `not null`.

When the type changes on PostgreSQL, `.Using` converts the existing values:

```go
table.Date("birthday").Change().Using("birthday::date")
```

<a name="renaming-and-dropping-columns"></a>
### Renaming and dropping columns

Rename and drop columns in `Alter`:

```go
return tx.Schema().Alter(ctx, "users", func(table *db.Blueprint) {
	table.RenameColumn("bio", "about")
	table.DropColumn("legacy_flags", "legacy_notes")
})
```

`DropColumn` takes one name or several, and drops the indexes on those columns too. `DropTimestamps`, `DropSoftDeletes`, and `DropRememberToken` drop the columns their counterparts add.

<a name="indexes"></a>
## Indexes

<a name="creating-indexes"></a>
### Creating indexes

An index lets the database find rows without reading the whole table, and a unique index also refuses a second row with the same value. Add an index on one column with a modifier, or on several columns with a blueprint method:

```go
return tx.Schema().Create(ctx, "users", func(table *db.Blueprint) {
	table.ID()
	table.String("email").Unique()
	table.ForeignID("team_id")
	table.Timestamps()

	table.Index("team_id", "created_at")
})
```

| Method | Index |
| --- | --- |
| `Primary(columns...)` | The primary key |
| `Unique(columns...)` | A unique index |
| `Index(columns...)` | An index |
| `FullText(columns...)` | A full-text index for a [full-text search](queries.md#full-text-search), on PostgreSQL, MySQL, and MariaDB |
| `SpatialIndex(columns...)` | A spatial index on a `Geometry` or `Geography` column, except on SQLite. MySQL and MariaDB index only a column that isn't nullable |
| `VectorIndex(column)` | A cosine-distance index for [vector similarity](queries.md#vector-similarity) search, on PostgreSQL and MariaDB |

Laravel names an index `{table}_{columns}_{kind}`, such as `users_email_unique` or `users_team_id_created_at_index`. Give it another name with `.Name`:

```go
table.Unique("team_id", "email").Name("users_team_email_unique")
```

`.Algorithm` picks the kind of index, such as `gin` for a PostgreSQL `JSONB` column:

```go
table.Index("attributes").Algorithm("gin")
```

A full-text index on PostgreSQL uses the `english` text search configuration. To use another, set it with `.Language("simple")`, and give the search the same `Language`, so searches use the index.

On PostgreSQL, building an index blocks writes to the table until the index is built. `.Online()` builds it without blocking writes. It can't run inside a transaction, so put it in a [migration without one](migrations.md#running-a-migration-without-a-transaction). Other databases ignore `.Online()`.

<a name="renaming-and-dropping-indexes"></a>
### Renaming and dropping indexes

Drop an index by its name:

```go
return tx.Schema().Alter(ctx, "users", func(table *db.Blueprint) {
	table.DropUnique("users_email_unique")
	table.DropIndex("users_team_id_created_at_index")
	table.RenameIndex("users_name_index", "users_display_name_index")
})
```

Use `DropUnique` for a unique index, `DropFullText`, `DropSpatialIndex`, and `DropVectorIndex` for those kinds, and `DropIndex` for the others, because PostgreSQL keeps a unique index as a constraint. `DropPrimary()` takes no arguments, because a table has only one primary key.

<a name="foreign-keys"></a>
## Foreign keys

A foreign key makes the database check that a row's key refers to a row that exists. `Constrained` adds one to a key column, and finds the table from the column's name, so `user_id` references `id` on `users`:

```go
return tx.Schema().Create(ctx, "posts", func(table *db.Blueprint) {
	table.ID()
	table.ForeignID("user_id").Constrained().CascadeOnDelete()
})
```

`References` names the table instead, and may name the columns it references. `Foreign` takes several columns. Chain column modifiers such as `.Nullable()` before `Constrained` or `References`, which return the foreign key rather than the column:

```go
table.ForeignID("author_id").Nullable().References("users").NullOnDelete()
table.ForeignUUID("team_uuid").References("teams", "uuid")
table.Foreign("order_number").References("orders", "number").CascadeOnUpdate()
```

These methods choose what happens when the referenced row is deleted or its key changes:

| Method | Effect |
| --- | --- |
| `CascadeOnDelete()`, `CascadeOnUpdate()` | Deletes the row, or changes its key |
| `RestrictOnDelete()`, `RestrictOnUpdate()` | Refuses the change |
| `NullOnDelete()`, `NullOnUpdate()` | Sets the key to NULL |
| `NoActionOnDelete()`, `NoActionOnUpdate()` | Refuses the change, checked at the end of the statement |

Laravel names a foreign key `{table}_{columns}_foreign`, such as `posts_user_id_foreign`. Give it another name with `.Name`. Drop it by its name, or drop the foreign key and its column together with `DropConstrainedForeignID`:

```go
table.DropForeign("posts_user_id_foreign")
table.DropConstrainedForeignID("author_id")
```

<a name="turning-foreign-key-checks-off"></a>
### Turning foreign key checks off

When you clear or seed tables, foreign keys can force an awkward order: you must delete the comments before the posts they belong to. `WithoutForeignKeyConstraints` runs your work in a transaction with the checks off, and turns them back on when the transaction ends, even if the work fails. Call it on a connection's schema, such as in a [seeder](seeding.md) or a console command:

```go
err := conn.Schema().WithoutForeignKeyConstraints(ctx, func(tx *db.DB) error {
	if _, err := tx.Table("posts").Delete(ctx); err != nil {
		return err
	}

	_, err := tx.Table("comments").Delete(ctx)
	return err
})
```

Pass `tx`, not `conn`, to the queries inside, since the checks are off only on the transaction's connection. On PostgreSQL and SQLite, leave every reference valid by the time the work ends. SQLite checks every reference before the commit. PostgreSQL can't turn checks off, so it delays only the checks of foreign keys created with `.Deferrable()` until the commit:

```go
table.ForeignID("post_id").Constrained().Deferrable()
```

<a name="check-constraints"></a>
## Check constraints

A check constraint is a condition every row must meet, such as a price that's never negative. The database refuses an insert or an update that breaks it, whichever code writes the row. Give the check a name, and write its condition in SQL:

```go
return tx.Schema().Create(ctx, "products", func(table *db.Blueprint) {
	table.ID()
	table.Decimal("price", 8, 2)
	table.Check("products_price_check", "price >= 0")
})
```

Write values into the condition, since it can't bind them. Drop a check by its name with `table.DropCheck("products_price_check")`. SQLite adds and drops a check by rebuilding the table, as it does when a column changes.

<a name="vector-columns"></a>
## Vector columns

A vector column stores an embedding for [vector similarity](queries.md#vector-similarity) search, with the number of dimensions your AI model's embeddings have. Vector columns work on PostgreSQL with the pgvector extension, and on MariaDB 11.7 or later. On PostgreSQL, `EnsureVectorExtension` installs pgvector if the database doesn't have it yet. MariaDB has vectors built in, so there it does nothing:

```go
func createDocumentsTable(ctx context.Context, tx *db.DB) error {
	if err := tx.Schema().EnsureVectorExtension(ctx); err != nil {
		return err
	}

	return tx.Schema().Create(ctx, "documents", func(table *db.Blueprint) {
		table.ID()
		table.String("title")
		table.Vector("embedding", 1536).Index()
	})
}
```

`.Index()` on a vector column adds a cosine-distance index, as `table.VectorIndex("embedding")` does, so similarity searches don't read every row. MariaDB can index only one vector column per table, and only one that isn't nullable.

<a name="inspecting-the-schema"></a>
## Inspecting the schema

Sometimes a migration needs to know what's already there. `HasTable` and `HasColumn` read the database's current schema:

```go
has, err := tx.Schema().HasColumn(ctx, "users", "email")
if err != nil {
	return err
}
if !has {
	return tx.Schema().Alter(ctx, "users", func(table *db.Blueprint) {
		table.String("email").Nullable()
	})
}

return nil
```

These methods read more of the schema:

| Method | Returns |
| --- | --- |
| `HasTable(ctx, table)` | Whether the table exists |
| `HasColumn(ctx, table, column)` | Whether the table has the column |
| `HasIndex(ctx, table, nameOrColumns...)`, `HasUnique(...)` | Whether the table has an index, or a unique index, with that name or on those columns in order |
| `Tables(ctx)`, `Views(ctx)` | The database's tables and views |
| `Columns(ctx, table)`, `Indexes(ctx, table)`, `ForeignKeys(ctx, table)` | The table's columns, indexes, and foreign keys |
| `Types(ctx)` | A PostgreSQL database's own types, such as its enums |

```go
indexed, err := tx.Schema().HasIndex(ctx, "orders", "user_id", "created_at")
```

Column types and defaults come back as each database reports them, so they differ between databases.
