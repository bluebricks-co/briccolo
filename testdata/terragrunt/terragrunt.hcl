terraform {
  source = "git::https://github.com/example/modules.git//vpc?ref=v1.0.0"
}

inputs = {
  vpc_name   = "production-vpc"
  cidr_block = "10.0.0.0/16"
}

dependency "vpc" {
  config_path = "../vpc"
}

dependency "database" {
  config_path = "../database"
}

remote_state {
  backend = "s3"
  config = {
    bucket = "my-terraform-state"
    key    = "prod/vpc/terraform.tfstate"
    region = "us-east-1"
  }
}

generate "provider" {
  path      = "provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<EOF
provider "aws" {
  region = "us-east-1"
}
EOF
}
