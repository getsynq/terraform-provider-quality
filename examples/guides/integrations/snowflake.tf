locals {
  # The integration and the Snowflake user share this name. Referencing one
  # from the other would create a dependency cycle.
  quality_user = "COALESCE_QUALITY"
  public_key   = quality_integration.snowflake.config.snowflake.key_pair.public_key
}

# An empty key_pair tells Coalesce Quality to generate the key pair. After
# create, the public key is available in config.snowflake.key_pair.public_key
# and in outputs.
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

# The public key is base64 without the PEM header and footer, which is the
# format Snowflake expects.
resource "snowflake_service_user" "quality" {
  name           = local.quality_user
  default_role   = "COALESCE_QUALITY_ROLE"
  rsa_public_key = local.public_key
}
