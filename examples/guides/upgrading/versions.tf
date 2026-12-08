terraform {
  required_providers {
    quality = {
      source = "getsynq/quality"
      # Any 0.x release from 0.1 on. A 1.0 release needs a change here.
      version = "~> 0.1"
    }
  }
}
