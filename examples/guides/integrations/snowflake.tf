locals {
  # The integration and the Snowflake user use the same name. A reference from
  # one to the other would make a cycle.
  quality_user = "COALESCE_QUALITY"
  public_key   = quality_integration.snowflake.config.snowflake.key_pair.public_key
}

# A key_pair with no keys: Coalesce Quality makes the key pair. The public key
# is in config.snowflake.key_pair.public_key, and in outputs after the create.
resource "quality_integration" "snowflake" {
  title = "snowflake-prod"
  config = {
    snowflake = {
      account   = "xy12345.eu-central-1"
      user      = local.quality_user
      role      = "COALESCE_QUALITY_ROLE"
      warehouse = "COALESCE_QUALITY_WH"
      databases = ["ANALYTICS"]
      key_pair  = {}
    }
  }
}

# The public key is base64 with no PEM header and footer, as Snowflake takes it.
resource "snowflake_service_user" "quality" {
  name           = local.quality_user
  default_role   = "COALESCE_QUALITY_ROLE"
  rsa_public_key = local.public_key
}
