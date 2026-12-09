terraform {
  required_providers {
    quality = {
      source = "getsynq/quality"
      # Any 0.x release from 0.1 onward. To use 1.0, change this constraint.
      version = "~> 0.1"
    }
  }
}
