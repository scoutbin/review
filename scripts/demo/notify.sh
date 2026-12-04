#!/bin/sh
# Sends a test notification.
TWILIO_KEY="${TWILIO_KEY:?set TWILIO_KEY}"
curl -s -u "$TWILIO_KEY:" https://example.invalid/notify
