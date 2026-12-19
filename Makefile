.PHONY: web build test dist clean

BINARY := fuda

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/fuda

test:
	go test -v -race ./...

dist: web
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/$(BINARY)-darwin-arm64 ./cmd/fuda
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/$(BINARY)-darwin-amd64 ./cmd/fuda
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/$(BINARY)-linux-amd64 ./cmd/fuda
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/$(BINARY)-linux-arm64 ./cmd/fuda
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/$(BINARY)-windows-amd64.exe ./cmd/fuda

clean:
	rm -rf $(BINARY) dist web/dist
