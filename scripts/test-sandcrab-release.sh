#!/usr/bin/env bash
set -euo pipefail

# Run on a disposable Linux systemd host with cgroup v2. The caller supplies the
# official x86_64 archive and its verified release checksum.
archive=${1:?Usage: test-sandcrab-release.sh ARCHIVE SHA256}
digest=${2:?Pass the verified release SHA-256}
mode=${3:-}
[[ $(uname -m) == x86_64 && $(stat -fc %T /sys/fs/cgroup) == cgroup2fs ]]
[[ $digest =~ ^[0-9a-f]{64}$ ]]
test -x /usr/bin/python3
archive=$(realpath -- "$archive")
printf '%s  %s\n' "$digest" "$archive" | sha256sum --check --strict -

fixture=$(sudo mktemp -d /var/lib/poketto-sandcrab-XXXXXXXX)
[[ $fixture =~ ^/var/lib/poketto-sandcrab-[A-Za-z0-9]{8}$ ]]
name=${fixture##*/}
unit=$name.service
socket=$fixture/runtime/control.sock
cgroup=/sys/fs/cgroup/system.slice/$unit
staging=$(mktemp -d)
apparmor_loaded=false
started=false

cleanup() {
  status=$?
  trap - EXIT
  if (( status != 0 )) && $started && [[ $mode != --serve ]]; then
    sudo journalctl -u "$unit" --no-pager -n 150 >&2 || true
  fi
  if $started && [[ $(systemctl show "$unit" --property LoadState --value) != not-found ]] && ! sudo systemctl stop "$unit" && [[ $(systemctl show "$unit" --property LoadState --value) != not-found ]]; then
    echo "Failed to stop disposable Sandcrab unit $unit" >&2
    exit 1
  fi
  if $apparmor_loaded && ! sudo apparmor_parser -R "$fixture/apparmor"; then
    status=1
  fi
  sudo rm -rf --one-file-system -- "$fixture" || status=1
  rm -f -- "$staging"/{sandcrab,sandcrab-native,sandcrab-agent,sb,bwrap,poketto-tools,native.log,site.log} || status=1
  rmdir -- "$staging" || status=1
  exit "$status"
}
trap cleanup EXIT

sudo chmod 0755 "$fixture"
sudo install -d -m 0755 "$fixture/tools" "$fixture/storage" "$fixture/storage/data"
for part in sandcrab sandcrab-native sandcrab-agent sb bwrap; do
  unzip -p "$archive" "$part" > "$staging/$part"
  sudo install -m 0755 "$staging/$part" "$fixture/"
done
CGO_ENABLED=0 go build -trimpath -o "$staging/poketto-tools" ./cmd/poketto-tools
sudo install -m 0755 "$staging/poketto-tools" "$fixture/tools/"
printf 'host fixture\n' | sudo tee "$fixture/host-sentinel" >/dev/null
sudo chmod 0644 "$fixture/host-sentinel"
sudo -u nobody cat "$fixture/host-sentinel" >/dev/null

mounts=(/usr /bin /lib /lib64 /etc/ld.so.cache)
read_only=()
for mount in "${mounts[@]}"; do
  if [[ -e $mount ]]; then read_only+=("\"$mount\""); fi
done
mount_list=$(IFS=,; printf '%s' "${read_only[*]}")
sudo install -m 0600 /dev/null "$fixture/config.toml"
sudo tee "$fixture/config.toml" >/dev/null <<EOF
[service]
runtime_root = "$fixture/runtime"
socket = "$socket"
client_uid = $(id -u)
client_gid = $(id -g)
cgroup_root = "$cgroup"
daemon_memory_bytes = 134217728
daemon_tasks_max = 128
max_sandboxes = 2
max_records = 32
max_output_bytes = 1048576

[storage]
root = "$fixture/storage"
require_quota = false
pool_bytes = 1073741824
# Intentionally differ from the legacy client and guest temporary disk limits.
max_volume_bytes = 50331648
max_volume_inodes = 3072
max_volumes = 12
max_records = 32

[profiles.poketto]
exec_user = "nobody"
tools = "$fixture/tools"
read_only = [$mount_list]
memory_bytes = 67108864
temporary_bytes = 67108864
temporary_inodes = 4096
transfer_bytes = 2097152
tasks_max = 64
cpu_quota_percent = 50
timeout_millis = 10000
session_ttl_millis = 60000
output_limit_bytes = 32768
network = "none"
reduce_host_metadata = true
host_calls = false

[profiles.pokettocalls]
exec_user = "nobody"
tools = "$fixture/tools"
read_only = [$mount_list]
memory_bytes = 67108864
temporary_bytes = 67108864
temporary_inodes = 4096
transfer_bytes = 2097152
tasks_max = 64
cpu_quota_percent = 50
timeout_millis = 10000
session_ttl_millis = 60000
output_limit_bytes = 32768
network = "none"
reduce_host_metadata = true
host_calls = true
EOF

apparmor=()
restriction=/proc/sys/kernel/apparmor_restrict_unprivileged_userns
if [[ -r $restriction && $(<"$restriction") == 1 ]]; then
  # Same service-scoped userns permission as Sandcrab's installed unit.
  sudo tee "$fixture/apparmor" >/dev/null <<EOF
abi <abi/4.0>,
profile $name flags=(unconfined) {
  userns,
}
EOF
  sudo apparmor_parser -a "$fixture/apparmor"
  apparmor_loaded=true
  apparmor=(--property "AppArmorProfile=$name")
fi

started=true
sudo systemd-run --quiet --collect --unit "$unit" --slice system.slice \
  --property Delegate=yes --property MemoryMax=448M --property MemorySwapMax=0 \
  --property CPUQuota=100% --property TasksMax=512 --property KillMode=control-group \
  --property Environment=PATH=/usr/bin:/bin "${apparmor[@]}" \
  "$fixture/sandcrab" serve --config "$fixture/config.toml"

for (( attempt=0; attempt<100; attempt++ )); do
  if [[ -S $socket ]] && curl --silent --fail --noproxy '*' --connect-timeout 1 --max-time 2 \
    --unix-socket "$socket" http://sandcrab/v1/info > /dev/null; then
    break
  fi
  sleep .2
done
test "$attempt" -lt 100
test "$(systemctl show "$unit" --property ControlGroup --value)" = "/system.slice/$unit"
for controller in cpu memory pids; do grep -qw "$controller" "$cgroup/cgroup.controllers"; done

export POKETTO_TEST_SANDCRAB_SOCKET=$socket
# A sourcing caller owns the EXIT trap and runs its own client against this socket.
if [[ $mode == --serve ]]; then return 0; fi

export POKETTO_TEST_SANDCRAB_PROFILE=poketto
export POKETTO_TEST_VOLUME_GRANT=50331648/3072
export POKETTO_TEST_SANDCRAB_SENTINEL=$fixture/host-sentinel
go test -count=1 -run '^TestNativeRelease$' -v ./internal/sandbox | tee "$staging/native.log"
grep -q '^--- PASS: TestNativeRelease ' "$staging/native.log"
grep -q -- '--- PASS: TestNativeRelease/toolbox ' "$staging/native.log"
if [[ -n ${POKETTO_TEST_DATABASE_URL:-} ]]; then
  (
    # The sourced fixture owns a separate unit, temporary directory and EXIT trap.
    export POKETTO_TEST_FIRST_SOCKET=$socket
    source scripts/test-sandcrab-release.sh "$archive" "$digest" --serve
    go test -count=1 -tags sandcrabpair -run '^TestNativeAgentPair$' -v ./internal/site | tee "$staging/site.log"
    grep -q '^--- PASS: TestNativeAgentPair ' "$staging/site.log"
  )
  go test -count=1 -run '^TestNativeAgentExecution$' -v ./internal/site | tee "$staging/site.log"
  grep -q '^--- PASS: TestNativeAgentExecution ' "$staging/site.log"
  export POKETTO_TEST_SANDCRAB_PROFILE=pokettocalls POKETTO_TEST_HOST_CALLS=on
  go test -count=1 -run '^TestNativeAgentExecution$' -v ./internal/site | tee "$staging/site.log"
  grep -q -- '--- PASS: TestNativeAgentExecution/owner_publication ' "$staging/site.log"
  grep -q -- '--- PASS: TestNativeAgentExecution/image_permissions ' "$staging/site.log"
  grep -q -- '--- PASS: TestNativeAgentExecution/native_selective_saves ' "$staging/site.log"
  go build -trimpath -o bin/poketto-eval ./cmd/poketto
  python3 scripts/deepseek_eval.py
fi
