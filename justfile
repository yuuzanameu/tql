set default-list := true

binary := "tql"

run:
  go run ./cmd

build:
  go build -o bin/tql ./cmd

build-run:
  go build -o bin/tql ./cmd && ./bin/tql

test:
  go run ./cmd -fake 5000000 -latency 100ms -cols 20

export-binary:
  just build
  cp bin/{{binary}} ~/.local/bin/{{binary}}

release-speed:
  mkdir -p bin
  go build -trimpath -o bin/{{binary}} ./cmd

release-size:
  mkdir -p bin
  go build -trimpath -ldflags="-s -w" -o bin/{{binary}} ./cmd
