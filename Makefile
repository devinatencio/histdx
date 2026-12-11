BIN := histdx
PKG := .

.PHONY: build run demo test vet fmt install clean snapshot

build:
	go build -o $(BIN) $(PKG)

run: build
	./$(BIN)

demo: build
	./$(BIN) demo

install:
	go install $(PKG)

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

snapshot: build
	./$(BIN) snapshot --demo --w 118 --h 32

clean:
	rm -f $(BIN)

bench: build
	./$(BIN) bench --events 500000
