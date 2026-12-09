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
