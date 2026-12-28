# EV-1: Ask every client for a token

OPEN · created 2026-12-20

Anyone who can reach the notes server can use it. Ask for a shared token instead.

- The token comes from the `NOTES_TOKEN` environment variable. The server refuses to start without it.
- Every request but `GET /health` needs an `Authorization: Bearer <token>` header, and gets 401 without it.

## Done when

- A request with no token, or a wrong one, gets 401.
- The health check still answers without a token.
