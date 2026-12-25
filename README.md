# kubepilot

AI-Powered Kubernetes Troubleshooting and Operations Platform

KubePilot is in early development. The Go Kubernetes service currently provides health endpoints
only; the AI service and frontend are planned. See the [project plan](plans/project.md).

## Quick start

With Go 1.24 or later installed, start the Kubernetes service:

```bash
cd services/kubernetes-service
go run ./cmd/server
```

Then check it from another terminal:

```bash
curl http://localhost:8080/api/v1/health
```

## Documentation

- [Kubernetes service development](docs/development/kubernetes-service.md)
- [Kubernetes service OpenAPI specification](contracts/openapi/kubernetes-service.yaml)
- [Architecture decision records](docs/decisions/README.md)
- [Cursor configuration](docs/development/cursor-configuration.md)
