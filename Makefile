.PHONY: build test check install

build:
	cliamp plugins build .

test:
	go test ./...

check: test build
	cliamp plugins check telegram.wasm
	cliamp plugins test telegram.wasm

install: check
	cliamp plugins install ./telegram.wasm
