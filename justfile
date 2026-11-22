set default-list := true

binary := "tql"

run:
  go run ./cmd/tql

build:
  go build -o bin/tql ./cmd/tql

build-run:
  go build -o bin/tql ./cmd/tql && ./bin/tql

test:
  go run ./cmd/tql -fake 5000000 -latency 100ms -cols 20

release-speed:
  mkdir -p bin
  go build -trimpath -o bin/{{binary}} ./cmd/tql

release-size:
  mkdir -p bin
  go build -trimpath -ldflags="-s -w" -o bin/{{binary}} ./cmd/tql

export-binary:
  just release-size
  cp bin/{{binary}} ~/.local/bin/{{binary}}
