# A nightly job that checks in as "nightly-backup".
resource "rustrak_cron_monitor" "nightly_backup" {
  project_id          = rustrak_project.api.id
  name                = "Nightly backup"
  crontab             = "0 3 * * *"
  timezone            = "Europe/Prague"
  max_runtime_minutes = 90
}

# A job that runs every 15 minutes; open an issue after two misses in a row.
resource "rustrak_cron_monitor" "sync" {
  project_id              = rustrak_project.api.id
  name                    = "Catalogue sync"
  slug                    = "catalogue-sync"
  interval                = { value = 15, unit = "minute" }
  failure_issue_threshold = 2
}
