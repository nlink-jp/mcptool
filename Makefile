# mcptool is a library. `build` compiles every package.

.PHONY: build test vet vuln clean

build:
	go build ./...

test:
	go test -race ./...

vet:
	go vet ./...

vuln:
	govulncheck ./...

clean:
	rm -rf dist
