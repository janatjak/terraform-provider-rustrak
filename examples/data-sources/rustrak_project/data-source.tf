# Look up a project managed elsewhere, by slug or by numeric ID.
data "rustrak_project" "frontend" {
  slug = "frontend"
}

output "frontend_dsn" {
  value = data.rustrak_project.frontend.dsn
}
