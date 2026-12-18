# Keep errors for 90 days, transactions for 30, logs for 14, uptime checks,
# cron check-ins and session replays for 30 and source maps for 180 days
# after their last use, except for the API project, which keeps its errors
# for a year. Clean up nightly at 02:00 UTC.
resource "rustrak_retention" "this" {
  events_days       = 90
  transactions_days = 30
  logs_days         = 14
  uptime_days       = 30
  crons_days        = 30
  replays_days      = 30
  debug_files_days  = 180
  hour              = 2

  project_overrides = [
    {
      project_id        = rustrak_project.api.id
      events_days       = 365
      transactions_days = 30
      logs_days         = 14
      uptime_days       = 30
      crons_days        = 30
      replays_days      = 30
      debug_files_days  = 180
    },
  ]
}
