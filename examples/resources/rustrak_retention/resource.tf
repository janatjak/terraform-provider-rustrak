# Keep errors for 90 days, transactions for 30, logs for 14 and uptime checks
# and cron check-ins for 30, except for the API project, which keeps its
# errors for a year. Clean up nightly at 02:00 UTC.
resource "rustrak_retention" "this" {
  events_days       = 90
  transactions_days = 30
  logs_days         = 14
  uptime_days       = 30
  crons_days        = 30
  hour              = 2

  project_overrides = [
    {
      project_id        = rustrak_project.api.id
      events_days       = 365
      transactions_days = 30
      logs_days         = 14
      uptime_days       = 30
      crons_days        = 30
    },
  ]
}
