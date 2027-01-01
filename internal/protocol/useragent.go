package protocol

// UserAgent identifies ox on outbound HTTP requests. Some MCP endpoints
// sit behind a CDN that rejects requests with no User-Agent at all.
const UserAgent = "ox/1.0"
