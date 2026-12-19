#!/bin/bash
# Executed only by the Windows host, inside fresh user, mount and net namespaces.
set -euo pipefail
umask 077
wrap=$1
archive=$2
mode=${3:-none}
seed=${4:--}
test "$(id -u)" = 0
printf 'BOOT\n'
read -r -t 20 stage
[[ "$stage" = prepare ]]
test "$(sha256sum < "$wrap")" = 'af662c55cd85178a58da083220a9348c4a7d3c24333fd0bc7badb18c93392987  -'
test "$(sha256sum < "$archive")" = '7226736c2339719cda28fbf3a54d71aa63bcefe376e98cef00034268dab24840  -'
mount -n -t tmpfs -o size=256m,nosuid,nodev tmpfs ram
mkdir ram/job ram/probe ram/seed
tar -xzf "$archive" -C ram --no-same-owner --exclude='go/src/cmd' --exclude='*/testdata' --exclude='*_test.go' go/src go/VERSION go/go.env go/bin/go go/pkg/include go/pkg/tool/linux_amd64/{compile,asm,link,vet,preprofile}
# A seed contains only the cache produced by the trusted boundary probe.
# Check a private copy before unpacking. Never import a project test cache.
case "$mode" in
 none|export) ;;
 *)
  [[ "$mode" =~ ^[0-9a-f]{64}$ && -f "$seed" && ! -L "$seed" ]] || exit 7
  [[ $(stat -c %s "$seed") -le 50331648 ]] || exit 7
  cp -- "$seed" ram/seed.tgz
  test "$(sha256sum < ram/seed.tgz)" = "$mode  -" || exit 7
  tar -xzf ram/seed.tgz -C ram/seed --no-same-owner
  rm -f ram/seed.tgz
  ;;
esac
printf 'module sample.invalid/ready\n\ngo 1.25\n' > ram/probe/go.mod
cat > ram/probe/probe_test.go <<'EOF'
package ready
import ("testing";"os";"strings";_ "crypto/sha256";_ "encoding/hex")
func TestBoundary(t *testing.T) {
 for _,p:=range []string{"/mnt","/home","/usr/bin","/bin/sh","/etc/passwd","/proc/1/root/mnt"}{
  if _,err:=os.Stat(p);!os.IsNotExist(err){t.Fatal("unexpected mount")}
 }
 if os.WriteFile("/work/forbidden",nil,0600)==nil{t.Fatal("writable copy")}
 if os.Getenv("WSL_INTEROP")!=""||os.Getenv("WSLENV")!=""{t.Fatal("inherited host")}
 b,err:=os.ReadFile("/proc/net/dev")
 if err!=nil||strings.Count(string(b),":")>1{t.Fatal("unexpected interfaces")}
}
EOF
ulimit -c 0
ulimit -n 128
ulimit -f 65536
ulimit -t 35
ulimit -u 100
# Nothing from the tested copy becomes a control message. Preserve stdin for
# cancellation. The only accepted requests are a nonce and a fixed operation.
execute() {
 local source=$1 operation=$2 target=$3 focus=$4
 local -a args mounts=()
 local proxy=off
 # The boundary probe never sees a project or a module bundle.
 if [[ "$source" =~ ^[a-f0-9]{24}$ && -d "$source-modules" && ! -L "$source-modules" ]]; then
  mounts=(--ro-bind "$PWD/$source-modules" /modules)
  proxy=file:///modules
 fi
 case "$operation" in
  test)
   args=(test -json -vet=off -count=1 -p=1 -timeout=8s)
   if [[ "$focus" != - ]]; then args+=(-run "^$focus$"); fi
   args+=("$target");;
  build) [[ "$focus" = - ]] || exit 3; args=(build -p=1 -o /dev/null "$target");;
  *) exit 3;;
 esac
 mount -n -t tmpfs -o size=232m,nosuid,nodev tmpfs ram/job
 mkdir ram/job/tmp ram/job/tmp/cache
 # Only the built-in probe can populate the seed. Avoid copying it into
 # another tmpfs and copying it back again during toolchain setup.
 if [[ "$source" = ram/probe ]]; then
  mounts=(--bind "$PWD/ram/seed" /tmp/cache)
 else
  cp -a ram/seed/. ram/job/tmp/cache/
 fi
 # There is no shell or writable source mount inside the test namespace.
 /usr/bin/timeout -k 2 55 /usr/bin/env -i HOME=/tmp TMPDIR=/tmp GOCACHE=/tmp/cache \
  GOMAXPROCS=1 GOMEMLIMIT=80MiB GOFLAGS='-mod=readonly -buildvcs=false' GOTOOLCHAIN=local \
  CGO_ENABLED=0 GOWORK=off GOPROXY="$proxy" GOSUMDB=off GOTELEMETRY=off GOROOT=/sdk PATH=/sdk/bin \
  "$wrap" --unshare-all --die-with-parent --new-session --cap-drop ALL \
  --ro-bind "$PWD/ram/go" /sdk --ro-bind "$PWD/$source" /work --bind "$PWD/ram/job/tmp" /tmp "${mounts[@]}" \
  --proc /proc --dev /dev --chdir /work /sdk/bin/go "${args[@]}" </dev/null >ram/job/result 2>&1 &
 pid=$!
 local rc=0
 while kill -0 "$pid" 2>/dev/null; do
  # read returns 1 on EOF and >128 on a timeout. A line during execution cancels.
  read -r -t 0.15 control && exit 4
  (( $? > 128 )) || exit 4
  (( $(stat -c %s ram/job/result) <= 262144 )) || exit 5
 done
 wait "$pid" || rc=$?
 pid=
 if [[ "$source" = ram/probe ]]; then
  [[ "$rc" = 0 ]] && grep -q '"Action":"pass".*"Test":"TestBoundary"' ram/job/result || exit 6
 else
  bytes=$(stat -c %s ram/job/result)
  (( bytes <= 262144 )) || exit 5
  printf 'RESULT %d %d\n' "$rc" "$bytes"
  cat ram/job/result
 fi
 umount -n ram/job
}
trap 'if [[ -n "${pid:-}" ]] && kill -0 "$pid" 2>/dev/null; then kill -TERM "$pid" 2>/dev/null || true; fi' EXIT
execute ram/probe test ./... -
if [[ "$mode" = export ]]; then
 # Export once, before accepting any requests. Do not share the project cache.
 ( set -C; tar -C ram/seed -cf - . | gzip -1 > seed.tgz )
 test "$(stat -c %s seed.tgz)" -le 50331648
 printf 'READY\n'
 read -r -t 12 ignored || :
 exit 0
fi
printf 'READY\n'
while read -r -t 120 token operation target focus; do
 [[ "$token" =~ ^[a-f0-9]{24}$ ]] || exit 3
 [[ "$target" = . || "$target" = ./... || "$target" =~ ^\./[a-zA-Z0-9_][a-zA-Z0-9_-]*(/[a-zA-Z0-9_][a-zA-Z0-9_-]*)*(/\.\.\.)?$ ]] || exit 3
 [[ "$focus" = - || "$focus" =~ ^Test[A-Za-z0-9_]+$ ]] || exit 3
 execute "$token" "$operation" "$target" "$focus"
done
