data "aws_ssm_parameter" "vpc" { name = "/platform/network/vpc-id" }
data "aws_ssm_parameter" "public_subnets" { name = "/platform/network/public-subnet-ids" }
data "aws_ssm_parameter" "db_security_group" { name = "/platform/postgres/security-group-id" }
data "aws_vpc" "shared" {
  id = data.aws_ssm_parameter.vpc.value
  lifecycle {
    postcondition {
      condition     = self.id == "vpc-0bdd0f13b1cb22fdd" && self.cidr_block == "10.40.0.0/16"
      error_message = "This deployment is restricted to the verified shared development VPC."
    }
  }
}
data "aws_db_instance" "shared" { db_instance_identifier = "development-shared-postgres" }
data "aws_network_interface" "shared_nat" { id = "eni-07c348fed89d959ba" }
resource "aws_subnet" "private" {
  for_each                = local.private_cidrs
  vpc_id                  = data.aws_vpc.shared.id
  cidr_block              = each.value
  availability_zone       = each.key
  map_public_ip_on_launch = false
  tags                    = { Name = "${local.name}-private-${each.key}" }
}
resource "aws_route_table" "private" {
  vpc_id = data.aws_vpc.shared.id
  tags   = { Name = "${local.name}-private" }
}
resource "aws_route" "shared_nat" {
  route_table_id         = aws_route_table.private.id
  destination_cidr_block = "0.0.0.0/0"
  network_interface_id   = data.aws_network_interface.shared_nat.id
  lifecycle {
    precondition {
      condition     = data.aws_network_interface.shared_nat.vpc_id == data.aws_vpc.shared.id
      error_message = "The shared NAT must belong to the verified development VPC."
    }
  }
}
resource "aws_route_table_association" "private" {
  for_each       = aws_subnet.private
  subnet_id      = each.value.id
  route_table_id = aws_route_table.private.id
}
resource "aws_security_group" "edge" {
  name        = "${local.name}-edge"
  description = "HTTPS entry point; all forwarding actions require Google authentication"
  vpc_id      = data.aws_vpc.shared.id
}
resource "aws_security_group" "runtime" {
  name        = "${local.name}-runtime"
  description = "Private HomeChef tasks; no direct public access"
  vpc_id      = data.aws_vpc.shared.id
}
resource "aws_vpc_security_group_ingress_rule" "https" {
  security_group_id = aws_security_group.edge.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}
resource "aws_vpc_security_group_egress_rule" "edge_to_runtime" {
  security_group_id            = aws_security_group.edge.id
  referenced_security_group_id = aws_security_group.runtime.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}
resource "aws_vpc_security_group_egress_rule" "edge_oidc" {
  security_group_id = aws_security_group.edge.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}
resource "aws_vpc_security_group_ingress_rule" "runtime_from_edge" {
  security_group_id            = aws_security_group.runtime.id
  referenced_security_group_id = aws_security_group.edge.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}
resource "aws_vpc_security_group_egress_rule" "runtime_https" {
  security_group_id = aws_security_group.runtime.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}
resource "aws_vpc_security_group_egress_rule" "runtime_database" {
  security_group_id            = aws_security_group.runtime.id
  referenced_security_group_id = data.aws_ssm_parameter.db_security_group.value
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}
resource "aws_vpc_security_group_ingress_rule" "database_from_homechef" {
  security_group_id            = data.aws_ssm_parameter.db_security_group.value
  referenced_security_group_id = aws_security_group.runtime.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
  description                  = "HomeChef development only; dedicated logical database and credentials"
}
