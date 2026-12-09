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
