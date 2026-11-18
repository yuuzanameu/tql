set default-list := true

run:
  go run ./cmd

build:
  go build -o bin/tql ./cmd

build-run:
  go build -o bin/tql ./cmd && ./bin/tql
