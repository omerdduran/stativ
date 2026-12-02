.PHONY: build test vet

build:
	go build -trimpath -o stativ .

test:
	go test ./...

vet:
	go vet ./...
