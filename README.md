# tg-chatwoot-bridge

Bridge between Telegram (personal account) and [Chatwoot](https://www.chatwoot.com/) via MTProto + REST API.

- Incoming Telegram messages → Chatwoot conversations
- Outgoing Chatwoot messages → Telegram
- Supports text, photos, documents
- Persistent storage via SQLite
- Built-in [ngrok](https://ngrok.com/) tunnel (no separate binary needed)
- Single self-contained binary

## Quick start

### 1. Configure

```bash
cp config.example.json config.json
# Edit config.json with your credentials
```

| Field | Description |
|---|---|
| `telegram.api_id` | From https://my.telegram.org/apps |
| `telegram.api_hash` | From https://my.telegram.org/apps |
| `telegram.phone` | Your phone number |
| `chatwoot.url` | Chatwoot server URL |
| `chatwoot.access_token` | Profile → Access Token |
| `chatwoot.account_id` | From URL: `/accounts/1/...` |
| `chatwoot.inbox_id` | From URL: `/inboxes/3/...` |
| `chatwoot.host_header` | Optional: override Host header |
| `chatwoot.skip_tls_verify` | Skip TLS verification (self-signed cert) |
| `ngrok.authtoken` | From https://dashboard.ngrok.com |

### 2. Build & run

```bash
go mod tidy
go build -o tg-chatwoot-bridge .
./tg-chatwoot-bridge
```

On first run, enter the SMS code when prompted. Session is saved to `session.json`.

### 3. Configure Chatwoot webhook

After startup, the webhook URL is printed to the console:
```
Webhook URL: https://xxxx.ngrok-free.dev/chatwoot-webhook
```

Add it in Chatwoot: **Settings → Integrations → Webhooks → New Webhook**
- Check ✅ **Message Created**

## Building for Linux (from Windows)

```bash
GOOS=linux GOARCH=amd64 go build -o tg-chatwoot-bridge-linux .
```
