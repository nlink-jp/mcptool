# mcptool is a library. `build` compiles every package; the snapshot command
# (cmd/mcpsnap, used with go run) is the only binary, and it goes to dist/.

.PHONY: build test vet vuln clean

build:
	go build ./...
	go build -o dist/mcpsnap ./cmd/mcpsnap

# test also builds the stdout guard for the platforms the servers ship
# (design §4: Dup3 on linux, Dup2 on the other unixes, nothing elsewhere).
test:
	go test -race ./...
	GOOS=linux GOARCH=arm64 go vet ./...
	GOOS=linux GOARCH=amd64 go vet ./...
	GOOS=windows GOARCH=amd64 go vet ./...

vet:
	go vet ./...

vuln:
	govulncheck ./...

clean:
	rm -rf dist
