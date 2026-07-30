# HTTP/3 (QUIC) Edge API Gateway

This directory contains the edge API Gateway configuration powering low-latency transport (HTTP/3 over UDP/QUIC), SSL termination, security header injection, and gRPC routing.

## 🚀 Key Features

1. **HTTP/3 (QUIC) Transport**: Enables zero-RTT session resumption and packet loss resilience for mobile clients.
2. **Reverse Proxy & Load Balancing**:
   - `/v1/embeddings*` & `/v1/recommendations*` -> Python AI Microservice (`:8000`)
   - `/ai.v1.InferenceService/*` -> gRPC HTTP/2 Cleartext (`h2c://ai_recommendation:50051`)
   - `/*` -> Primary Go API Engine (`:8080`)
3. **Security Headers**: Injects HSTS, X-Frame-Options, CSP, and X-Content-Type-Options automatically.

## 🛠 Usage

```bash
docker compose -f docker-compose.gateway.yml up -d
```
