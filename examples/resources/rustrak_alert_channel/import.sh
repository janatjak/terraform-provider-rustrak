# Import a channel by its numeric ID. Write-only secrets cannot be imported:
# add them to the configuration before the next change, which would otherwise
# clear them, and bump secrets_wo_version once to send them.
tofu import rustrak_alert_channel.slack 3
