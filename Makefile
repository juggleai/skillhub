.PHONY: test-server test-web build-web smoke-web-go

test-server:
	cd server && GOPATH=/private/tmp/juggle-skillhub-gopath GOMODCACHE=/private/tmp/juggle-skillhub-gomodcache GOCACHE=/private/tmp/juggle-skillhub-gocache go test ./...

test-web:
	cd web && pnpm typecheck && pnpm test

build-web:
	cd web && pnpm build

smoke-web-go:
	./scripts/smoke-web-go.sh
