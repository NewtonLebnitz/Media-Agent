#!/bin/sh
# Optional Linux/amd64 build for WSL mounts with limited timestamp support.
# Run from coding-go. Keep the binary and its private lib directory together.
set -eu
test -f go.mod
test "$(go env GOOS)/$(go env GOARCH)" = linux/amd64
out="$PWD/.runtime/build"
case "$out" in *[[:space:]]*) echo 'Build in a checkout without spaces.' >&2; exit 2;; esac
mkdir -p .runtime
mkdir "$out"
mkdir "$out/lib"

export CGO_ENABLED=1
go mod download
go mod verify
module=$(go list -m -f '{{.Dir}}' github.com/mattn/go-sqlite3)
test -n "$module"
# The driver disables its bundled header when built with the libsqlite3 tag.
# Use the same header and amalgamation for the private shared library.
sed '1s/^#ifndef USE_LIBSQLITE3$/#if 1/' "$module/sqlite3-binding.h" > "$out/lib/sqlite3.h"
gcc -O0 -g0 -fPIC -shared -Wl,-soname,libsqlite3.so \
    -DSQLITE_OMIT_LOAD_EXTENSION -DSQLITE_THREADSAFE=1 -DSQLITE_ENABLE_COLUMN_METADATA \
    -o "$out/lib/libsqlite3.so" "$module/sqlite3-binding.c" -lpthread -lm -ldl
export CGO_CFLAGS="-O0 -g0 -I$out/lib" CGO_LDFLAGS="-g0 -L$out/lib"
export LD_LIBRARY_PATH="$out/lib"
tags=libsqlite3,sqlite_omit_load_extension
flags='-linkmode=internal -s -w -r $ORIGIN/lib'
go build -p 1 -tags "$tags" -ldflags "$flags" -o "$out/media-code" ./cmd/media-code-linux
go test -p 1 -tags "$tags" -vet=off -c -ldflags "$flags" -o "$out/checks" ./cmd/media-code-linux
go vet -tags "$tags" ./...
unset LD_LIBRARY_PATH
"$out/checks" -test.v -test.parallel=1 -test.timeout=180s
"$out/media-code" --help
