# Each import block maps a resource address in your configuration to the id
# of an object in Coalesce Quality.
import {
  to = quality_owner.finance
  id = "5b0c7f43-6f8e-4b8e-9d3a-0f4c3a1e7b11"
}

import {
  to = quality_ownership.finance_marts
  id = "3e9c6f41-5a7d-4f8e-b1a2-cd3e4f506172"
}

import {
  to = quality_data_product.finance
  id = "9d1e2f30-4b5c-4d6e-8f70-81a2b3c4d5e6"
}

# A workspace user is imported by email.
import {
  to = quality_user.alice
  id = "alice@example.com"
}

# A domain member is imported by the domain UUID and the user UUID, separated
# by a slash.
import {
  to = quality_domain_member.alice_finance
  id = "8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01/1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed"
}
