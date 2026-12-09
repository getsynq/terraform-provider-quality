---
page_title: "Asset selection"
description: |-
  How to select the assets of an ownership or a data product by folder, connection, type, annotation, mark, lineage or pinned asset.
---

# Asset selection

An asset is a table, a view, a dbt model, a dashboard and so on. Ownerships and data products each
select a set of assets. This guide explains how to write a selection that stays correct as your assets
change.

## How a selection works

A selection is a ResolverQL query in a `resolver_ql` attribute, for example `with_type("table")`. These
attributes take a selection:

- `selection.query.resolver_ql` of `quality_ownership`.
- `definition.parts[*].query.resolver_ql` of `quality_data_product` and `quality_domain`.
- `issue_lifecycle.trigger.resolver_ql` and `schema_change.trigger.resolver_ql` of `quality_alert`.

The API stores the query text, and the server evaluates the selection every time it uses it, for
example when it routes an alert. New assets that match the selection join it automatically, and assets
that no longer match drop out of it.

The API stores a selection in a canonical form, which can differ from the text you wrote. The provider
compares the canonical forms of the two texts, so the plan shows no change when they are equal.

In HCL, escape each `"` inside the query as `\"`. To nest one selection inside another, use the
`format` function.

## Prefer rules over lists

Pick the first kind of selection on this list that does what you need:

1. A folder rule with `deep = true`. It selects all the assets in a schema, a database, a dbt project
   or a connection, and new tables in the folder join the selection.
2. A folder rule combined with a type, an annotation or a mark, for example the dbt models of a
   project, or the tables of a schema that are not deprecated.
3. Pinned assets, which are a list of individual assets. Use them only as a last resort. A pinned list
   is a snapshot, so new tables do not join it. If a pinned table is dropped or renamed, it silently
   leaves the selection.

## Do not hard-code opaque ids

Folders, connections and assets have opaque ids. Do not type an id or build one from parts, because the
id format can change. Instead, get each id and each selection text from a data source or a resource:

| Source | Provides |
|---|---|
| `quality_folder` | The `resolver_ql` of the assets in a folder, looked up by folder names or by an asset in the folder. |
| `quality_connection` | The `resolver_ql` of the assets of a connection, looked up by the connection title. |
| `quality_entity` | The `id` and the `resolver_ql` of one asset, looked up by its SQL name or its coordinates. |
| `quality_entities` | The `ids` and the `resolver_ql` of many assets, looked up by their SQL names. |
| `quality_data_product` | The `id` of a data product, for `selection.dataproduct_id` of an ownership and `definition.parts[*].dataproduct_id` of a domain. |
| `quality_domain` | The `id` of a domain, for `parent_id` and `definition.parts[*].domain_id` of another domain. |

`in_folder("finance")`, with a folder name in quotes, is not a valid selection and the API rejects it.
Use the `resolver_ql` from `quality_folder` instead.

## Examples

The examples use this owner:

```terraform
# The ownerships in this guide's examples all belong to this owner.
resource "quality_owner" "data_platform" {
  title = "Data platform"
  contacts = [
    { slack = { channel = "#data-platform" } },
  ]
}
```

### A schema or a database

`full_name` is the list of folder names from the top, as the catalog in the app shows them. For a
warehouse, that is the connection, the database and the schema. `folder_of` finds the folder of a table
that you know by its SQL name. `up` picks which folder above the table to use: `1` is the folder that
contains the table (for example the schema), and `2` is the folder above that (for example the
database).

```terraform
# A schema by its folder names (connection, database and schema) as shown in
# the catalog in the app. deep = true also selects the assets in subfolders.
data "quality_folder" "finance" {
  full_name = ["Snowflake production", "ANALYTICS", "FINANCE"]
  deep      = true
}

resource "quality_ownership" "finance_schema" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Finance schema"
      resolver_ql = data.quality_folder.finance.resolver_ql
    }
  }
}

# The schema of a table, found from the table's SQL name.
data "quality_folder" "marketing" {
  folder_of = {
    sql_fqn = "analytics.marketing.campaigns"
    up      = 1 # 1 is the schema of the table, 2 is the database
  }
  deep = true
}

resource "quality_ownership" "marketing_schema" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Marketing schema"
      resolver_ql = data.quality_folder.marketing.resolver_ql
    }
  }
}
```

### The dbt models of a project

`and` selects the assets that match all of its arguments.

```terraform
# The models of one dbt project, selected by the project folder and the type
# "model".
data "quality_folder" "shop" {
  full_name = ["shop"]
  deep      = true
}

resource "quality_ownership" "shop_models" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Shop dbt models"
      resolver_ql = format("and(%s, with_type(\"model\"))", data.quality_folder.shop.resolver_ql)
    }
  }
}
```

### A connection

```terraform
# Every asset of one connection, looked up by the connection title.
data "quality_connection" "snowflake_prod" {
  title = "Snowflake production"
}

resource "quality_ownership" "snowflake_prod" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Snowflake production"
      resolver_ql = data.quality_connection.snowflake_prod.resolver_ql
    }
  }
}

# Only the views in the connection.
resource "quality_ownership" "snowflake_prod_views" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Snowflake production views"
      resolver_ql = format("and(%s, with_type(\"view\"))", data.quality_connection.snowflake_prod.resolver_ql)
    }
  }
}
```

### An annotation, a mark, a platform, a type or a column

These selections do not need a lookup.

```terraform
# Assets that have the annotation "tier" with the value "gold".
resource "quality_ownership" "gold" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Gold tier"
      resolver_ql = "with_annotation(\"tier\", values=[\"gold\"])"
    }
  }
}

# Assets marked as certified.
resource "quality_ownership" "certified" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Certified assets"
      resolver_ql = "with_mark(\"certified\")"
    }
  }
}

# The assets of a schema, excluding deprecated assets.
resource "quality_ownership" "finance_current" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Finance schema, not deprecated"
      resolver_ql = format("except(%s, with_mark(\"deprecated\"))", data.quality_folder.finance.resolver_ql)
    }
  }
}

# All assets on one data platform.
resource "quality_ownership" "snowflake" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "All Snowflake assets"
      resolver_ql = "with_platform(\"snowflake\")"
    }
  }
}

# All assets of one type.
resource "quality_ownership" "tables" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "All tables"
      resolver_ql = "with_type(\"table\")"
    }
  }
}

# Assets that have a trait. The "is_monitorable" trait selects every asset
# that a monitor can run on.
resource "quality_ownership" "monitorable" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "All monitorable assets"
      resolver_ql = "with_type(traits=\"is_monitorable\")"
    }
  }
}

# Assets that have a "customer_id" column.
resource "quality_ownership" "customer_data" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Assets with customer_id"
      resolver_ql = "with_columns(\"customer_id\")"
    }
  }
}
```

The names you can use in a selection (types, traits, platforms and mark kinds) come from the ResolverQL
grammar of the API. The API rejects a selection that uses a name the grammar does not know.

### Upstream and downstream

`upstream_of` selects the assets that feed the assets of its argument, and `downstream_of` selects the
assets that use them.

```terraform
# The assets upstream of the finance schema, that is, the sources that feed it.
resource "quality_ownership" "finance_sources" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Upstream of finance"
      resolver_ql = format("upstream_of(%s)", data.quality_folder.finance.resolver_ql)
    }
  }
}

# The assets downstream of the finance schema, for example dashboards.
resource "quality_ownership" "finance_consumers" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Downstream of finance"
      resolver_ql = format("downstream_of(%s)", data.quality_folder.finance.resolver_ql)
    }
  }
}
```

### Pinned assets

A part with `entity_id` pins one asset in a data product. To pin many assets, use the `resolver_ql` of
`quality_entities`, so that one part covers the whole list.

```terraform
# One pinned table, with the entity id from a lookup.
data "quality_entity" "orders" {
  sql_fqn = "analytics.finance.orders"
}

# Several pinned tables from a single lookup.
locals {
  finance_tables = [
    "analytics.finance.invoices",
    "analytics.finance.payments",
    "analytics.finance.refunds",
  ]
}

data "quality_entities" "finance" {
  sql_fqns = local.finance_tables
}

resource "quality_data_product" "finance" {
  title = "Finance reporting"
  definition = {
    parts = [
      { entity_id = data.quality_entity.orders.id },
      { query = { resolver_ql = data.quality_entities.finance.resolver_ql } },
    ]
  }
}
```

### All the assets of a data product

An ownership can select a data product instead of a `resolver_ql`. Use this when a data product already
describes the assets.

```terraform
# Assign every asset of a data product to the owner. If the data product
# definition changes, the ownership follows it.
resource "quality_ownership" "finance_product" {
  owner_id = quality_owner.data_platform.id
  selection = {
    dataproduct_id = quality_data_product.finance.id
  }
}
```

### A warehouse without its dbt tables

`except(a, b)` selects the assets of `a` that are not in `b`.

```terraform
# The assets in the analytics database that no dbt model in the "shop" project
# builds. identities_of returns the tables of the dbt models, because a dbt
# model and its table are the same asset.
data "quality_folder" "analytics" {
  full_name = ["Snowflake production", "ANALYTICS"]
  deep      = true
}

locals {
  shop_models = format("and(%s, with_type(\"model\"))", data.quality_folder.shop.resolver_ql)
}

resource "quality_ownership" "analytics_without_dbt" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Analytics, not built by dbt"
      resolver_ql = format("except(%s, identities_of(%s))", data.quality_folder.analytics.resolver_ql, local.shop_models)
    }
  }
}
```

## One asset in more than one system

The API groups the records of the same asset from different systems into one identity group. For
example, a dbt model and the table that it builds are one asset. This has some consequences:

- A selection that matches the dbt model can also cover its table, so two ownerships (one by dbt project
  and one by warehouse schema) can select the same asset.
- `identities_of(x)` selects the other records of the assets of `x`, for example the tables of the dbt
  models. Combine it with `except`, as the last example shows.
- The `identity_entity_ids` attribute of `quality_entity` lists the entity ids in the identity group.

## Empty selections

A selection that matches no assets is valid, and the API accepts it. If the `resolver_ql` of an
ownership or a data product matches no assets, the plan shows a warning. The usual cause is a wrong
folder name or title in the configuration.

To get a warning in every plan when a lookup finds a different folder than you expect, add a `check`
block:

```terraform
# Warn during plan if the table has moved to another schema, which means
# folder_of no longer finds the folder you expect.
check "marketing_schema_is_expected" {
  assert {
    condition     = element(data.quality_folder.marketing.full_name, length(data.quality_folder.marketing.full_name) - 1) == "MARKETING"
    error_message = "The folder of analytics.marketing.campaigns is not the MARKETING schema."
  }
}
```

## Do not select by name

`with_name("orders")` searches for part of a name. It matches `orders`, `orders_archive` and
`customer_orders`, and every new asset with such a name. It is meant for searching in the app. To select
one table, use `quality_entity`. To select a group of tables, use a folder.
