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
