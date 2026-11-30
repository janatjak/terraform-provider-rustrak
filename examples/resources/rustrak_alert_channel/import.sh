# Import a channel by its numeric ID. Write-only secrets cannot be imported;
# bump secrets_wo_version once to send them from the configuration.
tofu import rustrak_alert_channel.slack 3
