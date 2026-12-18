#!/bin/bash
# Executed only by the Windows host, inside fresh user, mount and net namespaces.
set -euo pipefail
umask 077
wrap=$1
archive=$2
test "$(id -u)" = 0
printf 'BOOT\n'
read -r -t 20 stage
[[ "$stage" = prepare ]]
test "$(sha256sum < "$wrap")" = 'af662c55cd85178a58da083220a9348c4a7d3c24333fd0bc7badb18c93392987  -'
test "$(sha256sum < "$archive")" = '7226736c2339719cda28fbf3a54d71aa63bcefe376e98cef00034268dab24840  -'
mount -n -t tmpfs -o size=256m,nosuid,nodev tmpfs ram
mkdir ram/job ram/probe ram/seed
tar -xzf "$archive" -C ram --no-same-owner --exclude='go/src/cmd' --exclude='*/testdata' --exclude='*_test.go' go/src go/VERSION go/go.env go/bin/go go/pkg/include go/pkg/tool/linux_amd64/{compile,asm,link,vet,preprofile}
printf 'module sample.invalid/ready\n\ngo 1.25\n' > ram/probe/go.mod
cat > ram/probe/probe_test.go <<'EOF'
package ready
import ("testing";"os";"strings")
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
 local source=$1 operation=$2
 local -a args
 case "$operation" in
  all) args=(test -json -vet=off -count=1 -p=1 -timeout=8s ./...);;
  one) args=(test -json -vet=off -count=1 -p=1 -timeout=8s .);;
  build) args=(build -p=1 -o /tmp/out/ ./...);;
  *) exit 3;;
 esac
 mount -n -t tmpfs -o size=232m,nosuid,nodev tmpfs ram/job
 mkdir ram/job/tmp ram/job/tmp/cache
 cp -a ram/seed/. ram/job/tmp/cache/
 # There is no shell or writable source mount inside the test namespace.
 /usr/bin/timeout -k 2 55 /usr/bin/env -i HOME=/tmp TMPDIR=/tmp GOCACHE=/tmp/cache \
  GOMAXPROCS=1 GOMEMLIMIT=80MiB GOFLAGS='-mod=readonly -buildvcs=false' GOTOOLCHAIN=local \
  CGO_ENABLED=0 GOWORK=off GOPROXY=off GOSUMDB=off GOTELEMETRY=off GOROOT=/sdk PATH=/sdk/bin \
  "$wrap" --unshare-all --die-with-parent --new-session --cap-drop ALL \
  --ro-bind "$PWD/ram/go" /sdk --ro-bind "$PWD/$source" /work --bind "$PWD/ram/job/tmp" /tmp \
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
  cp -a ram/job/tmp/cache/. ram/seed/
 else
  bytes=$(stat -c %s ram/job/result)
  (( bytes <= 262144 )) || exit 5
  printf 'RESULT %d %d\n' "$rc" "$bytes"
  cat ram/job/result
 fi
 umount -n ram/job
}
trap 'if [[ -n "${pid:-}" ]] && kill -0 "$pid" 2>/dev/null; then kill -TERM "$pid" 2>/dev/null || true; fi' EXIT
execute ram/probe all
printf 'READY\n'
while read -r -t 120 token operation; do
 [[ "$token" =~ ^[a-f0-9]{24}$ ]] || exit 3
 execute "$token" "$operation"
done
