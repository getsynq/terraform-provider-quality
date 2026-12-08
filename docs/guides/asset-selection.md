---
page_title: "Asset selection"
description: |-
  How to select the assets of an ownership or a data product: folders, connections, types, annotations, marks, lineage and pinned assets.
---

# Asset selection

An asset is a table, a view, a dbt model, a dashboard and so on. An ownership and a data product select
a set of assets. This guide tells how to write a selection that stays correct when the assets change.

## How a selection works

A selection is a `resolver_ql` text, for example `with_type("table")`. These attributes take one:

- `selection.query.resolver_ql` of a `quality_ownership`.
- `definition.parts[*].query.resolver_ql` of a `quality_data_product` or a `quality_domain`.
- `issue_lifecycle.trigger.resolver_ql` and `schema_change.trigger.resolver_ql` of a `quality_alert`.

The API stores the text. The server evaluates the selection each time that it uses it, for example
when it routes an alert. A new asset that matches the selection joins it automatically. An asset that
no longer matches leaves it.

The API stores a selection in a canonical form, which can be different from the text that you write.
The provider compares the canonical forms of the two texts. If they are equal, the plan shows no change.

In HCL, write each `"` in the text as `\"`. To put one selection in another, use the `format` function.

## Select by rules, not by lists

Use the first kind of selection that does what you need:

1. A folder rule with `deep = true`: all the assets in a schema, a database, a dbt project or a
   connection. New tables in the folder join the selection.
2. A folder rule together with a type, an annotation or a mark: for example the dbt models of a
   project, or the tables of a schema that are not deprecated.
3. Pinned assets: a list of single assets. Use it last. A pinned list is a snapshot. A new table does
   not join it. If a pinned table is dropped or renamed, it leaves the selection, and nothing tells you.

## Do not type an opaque id

Folders, connections and assets have opaque ids. Do not type an id, and do not build one from parts.
The form of an id can change. Get each id and each selection text from a data source or a resource:

| Source | Gives |
|---|---|
| `quality_folder` | The `resolver_ql` of the assets in a folder, by the folder names or by an asset in the folder. |
| `quality_connection` | The `resolver_ql` of the assets of a connection, by the title of the connection. |
| `quality_entity` | The `id` and the `resolver_ql` of one asset, by its SQL name or its coordinates. |
| `quality_entities` | The `ids` and the `resolver_ql` of many assets, by their SQL names. |
| `quality_data_product` | The `id` of a data product, for `selection.dataproduct_id` of an ownership and `definition.parts[*].dataproduct_id` of a domain. |
| `quality_domain` | The `id` of a domain, for `parent_id` and `definition.parts[*].domain_id` of another domain. |

`in_folder("finance")` with a folder name in quotes is not a valid selection. The API refuses it. Use
the `resolver_ql` of `quality_folder`.

## Examples

The examples use this owner:

```terraform
# The ownerships in the examples of this guide belong to this owner.
resource "quality_owner" "data_platform" {
  title = "Data platform"
  contacts = [
    { slack = { channel = "#data-platform" } },
  ]
}
```

### A schema or a database

`full_name` is the list of the folder names from the top, as the catalog of the app shows them. For a
warehouse, this is the connection, the database and the schema. `folder_of` finds the folder of a table
that you know by its SQL name. `up` tells which folder above the table: `1` is the folder of the table, for example the schema,
`2` is the folder above it, for example the database.

```terraform
# A schema by its folder names: the connection, the database and the schema,
# as the catalog of the app shows them. deep = true also selects the assets in
# the subfolders.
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

# The schema of a table that you know by its SQL name.
data "quality_folder" "marketing" {
  folder_of = {
    sql_fqn = "analytics.marketing.campaigns"
    up      = 1 # the schema of the table; 2 is the database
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

`and` selects the assets that match each of its arguments.

```terraform
# The dbt models of one dbt project: the folder of the project, and the type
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
# All the assets of one connection, by the title of the connection.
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

# Only the views of the connection.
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

These selections need no lookup.

```terraform
# The assets with the annotation "tier" and the value "gold".
resource "quality_ownership" "gold" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Gold tier"
      resolver_ql = "with_annotation(\"tier\", values=[\"gold\"])"
    }
  }
}

# The certified assets.
resource "quality_ownership" "certified" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Certified assets"
      resolver_ql = "with_mark(\"certified\")"
    }
  }
}

# The assets of a schema, without the deprecated assets.
resource "quality_ownership" "finance_current" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "Finance schema, not deprecated"
      resolver_ql = format("except(%s, with_mark(\"deprecated\"))", data.quality_folder.finance.resolver_ql)
    }
  }
}

# The assets of one data platform.
resource "quality_ownership" "snowflake" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "All Snowflake assets"
      resolver_ql = "with_platform(\"snowflake\")"
    }
  }
}

# The assets of one type.
resource "quality_ownership" "tables" {
  owner_id = quality_owner.data_platform.id
  selection = {
    query = {
      name        = "All tables"
      resolver_ql = "with_type(\"table\")"
    }
  }
}

# The assets with one trait. The trait "is_monitorable" selects each asset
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

# The assets with the column "customer_id".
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

The names in a selection (types, traits, platforms and mark kinds) come from the selection grammar of
the API. If a name is not in the grammar, the API refuses the selection.

### Upstream and downstream

`upstream_of` selects the assets that feed the assets of its argument. `downstream_of` selects the
assets that use them.

```terraform
# The assets upstream of the finance schema: the sources that feed it.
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
`quality_entities`. The selection then has one part for the full list.

```terraform
# One pinned table: the entity id comes from a lookup.
data "quality_entity" "orders" {
  sql_fqn = "analytics.finance.orders"
}

# Many pinned tables in one lookup.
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

An ownership can select a data product in place of a `resolver_ql`. Use this if a data product
describes the assets already.

```terraform
# All the assets of a data product belong to the owner. If the definition of
# the data product changes, the ownership follows it.
resource "quality_ownership" "finance_product" {
  owner_id = quality_owner.data_platform.id
  selection = {
    dataproduct_id = quality_data_product.finance.id
  }
}
```

### A warehouse without the tables of dbt

`except(a, b)` selects the assets of `a` that are not in `b`.

```terraform
# The assets of the analytics database that no dbt model of the project "shop"
# builds. identities_of gives the tables of the dbt models, because a dbt
# model and its table are one asset.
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

The API joins the records of one asset from more than one system into one identity group. For example,
a dbt model and the table that it builds are one asset. Thus:

- A selection that matches the dbt model can also cover its table. Two ownerships, one by dbt project
  and one by warehouse schema, can select the same asset.
- `identities_of(x)` selects the other records of the assets of `x`, for example the tables of the dbt
  models. Use it with `except`, as the last example shows.
- The `identity_entity_ids` attribute of `quality_entity` lists the entity ids of the identity group.

## An empty selection

A selection that matches no assets is valid. The API accepts it. If the `resolver_ql` of an ownership
or a data product matches no assets, the plan shows a warning. Usually a folder name or a title in the
configuration is wrong.

To get a warning in each plan if a lookup finds another folder than you expect, add a `check` block:

```terraform
# Warn in the plan if the table moved to another schema, so that the folder
# that folder_of finds is not the one that you expect.
check "marketing_schema_is_expected" {
  assert {
    condition     = element(data.quality_folder.marketing.full_name, length(data.quality_folder.marketing.full_name) - 1) == "MARKETING"
    error_message = "The folder of analytics.marketing.campaigns is not the MARKETING schema."
  }
}
```

## Do not select by name

`with_name("orders")` is a search for a part of a name. It matches `orders`, `orders_archive` and
`customer_orders`, and it matches each new asset with such a name. Use it to search in the app. To
select one table, use `quality_entity`. To select a group of tables, use a folder.
