run:
	@go run ./cmd/main.go

up:
	docker compose build
	@gid="$${SF_DOCKER_GID:-}"; \
	if [ -z "$$gid" ]; then \
		gid="$$(docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true -v "$${SF_DOCKER_SOCKET:-/var/run/docker.sock}:/s:ro" --entrypoint stat software-factory:local -c %g /s)" || exit 1; \
		echo "SF_DOCKER_GID=$$gid, the group that owns Docker's socket as containers see it"; \
	fi; \
	SF_DOCKER_GID="$$gid" docker compose up -d --wait --remove-orphans
	@echo "Software Factory's engine is ready: its API is at http://$$(docker compose port engine 8080); open the page with software-factory-client"

dev:
	@go run ./dev/watch

down:
	docker compose down

fix:
	@go fix ./...
	@cd scripts/nocomments && go fix ./...

pins:
	@go run ./cmd/main.go check-pins

proctor:
	@sh proctor/env/run.sh

.PHONY: run up dev down fix pins proctor
