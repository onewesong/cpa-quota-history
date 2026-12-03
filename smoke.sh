#!/usr/bin/env bash
set -euo pipefail
: "${1:?usage: smoke.sh /path/to/CPA /path/to/plugin}"
: "${2:?missing plugin}"
case $(uname -s) in
  Linux) library=cpa-quota-history.so ;;
  Darwin) library=cpa-quota-history.dylib ;;
  *) echo "unsupported smoke test platform" >&2; exit 1 ;;
esac
CPA=$(realpath "$1")
PLUGIN=$(realpath "$2")
d=$(mktemp -d)
PID=''
trap 'if [[ -n "$PID" ]]; then kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; fi; rm -rf "$d"' EXIT
cd "$d"
mkdir -p plugins auth
cp "$PLUGIN" "plugins/$library"
port=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
cat > cpa.yaml <<CFG
config-version: 8
server:
  host: "127.0.0.1"
  port: $port
management:
  allow-remote: false
  secret-key: "synthetic-smoke-only-do-not-use"
  disable-control-panel: true
oauth:
  auth-dir: "$d/auth"
plugins:
  enabled: true
  dir: "$d/plugins"
  configs:
    cpa-quota-history:
      enabled: true
CFG
export CPA_QUOTA_LOCAL_URL="http://127.0.0.1:$port"
export CPA_QUOTA_MANAGEMENT_KEY="synthetic-smoke-only-do-not-use"
export CPA_QUOTA_HISTORY_DB="$d/history.sqlite3"
unset MANAGEMENT_PASSWORD
"$CPA" --local-model -config "$d/cpa.yaml" > "$d/server.log" 2>&1 &
PID=$!
resource="$CPA_QUOTA_LOCAL_URL/v0/resource/plugins/cpa-quota-history/dashboard"
api="$CPA_QUOTA_LOCAL_URL/v0/management/cpa-quota-history"
header="Authorization: Bearer $CPA_QUOTA_MANAGEMENT_KEY"
ok=false
for _ in $(seq 1 60); do
  if curl -sSf "$resource" -o page 2>/dev/null && grep -q 'CPA 额度历史' page; then ok=true;break;fi
  sleep .25
done
if [[ $ok != true ]]; then cat "$d/server.log"; exit 1; fi
[[ $(curl -sS -o unauthorized -w '%{http_code}' "$api/status") == 401 ]]
[[ $(curl -sS -X POST -o unauthorized -w '%{http_code}' "$api/refresh") == 401 ]]
[[ $(curl -sS -o /dev/null -w '%{http_code}' "$CPA_QUOTA_LOCAL_URL/v0/resource/plugins/cpa-quota-history/history") == 404 ]]
[[ $(curl -sS -o /dev/null -H "$header" -w '%{http_code}' "$api/history?id=invalid&days=7") == 400 ]]
curl -sSf -H "$header" "$api/status" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert d["accounts"]==[] and d["interval"]==300'
[[ $(curl -sS -X POST -H "$header" -o refresh.json -w '%{http_code}' "$api/refresh") == 202 ]]
target=$(python3 -c 'import json; print(json.load(open("refresh.json"))["target_run"])')
ok=false
for _ in $(seq 1 40); do
  if curl -sSf -H "$header" "$api/status" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert d["completed_runs"]>=int(sys.argv[1]) and d["accounts"]==[] and not d.get("error")' "$target" 2>/dev/null; then
    ok=true
    break
  fi
  sleep .1
done
if [[ $ok != true ]]; then cat "$d/server.log"; exit 1; fi
python3 - <<'PY'
import json,sqlite3,time
db=sqlite3.connect("history.sqlite3")
aid="abcdef012345abcdef012345"; now=int(time.time())
p=dict(key="weekly",label="常规额度 · 7 天",used=42,reset=now+5000,seconds=604800,at=now,allowed=True,reached=False)
a=dict(id=aid,auth_index="test-credential",provider="codex",label="Codex · abcdef01",plan="pro",checked=now,success=now,issue="",current=[p])
with db:
 db.execute("insert into accounts values(?,?)",(aid,json.dumps(a)))
 db.execute("insert into points values(?,?,?,?)",(aid,"weekly",now,json.dumps(p)))
PY
curl -sSf -H "$header" "$api/history?id=abcdef012345abcdef012345&days=7" | python3 -c 'import json,sys; p=json.load(sys.stdin); assert len(p)==1 and p[0]["used"]==42'
if [[ -n "${CPA_QUOTA_SMOKE_BROWSER:-}" ]]; then
 node "$CPA_QUOTA_SMOKE_BROWSER" "$resource" "$CPA_QUOTA_MANAGEMENT_KEY"
fi
echo "PASS: native CPA loader, protected data and refresh, immediate collection, credential-scoped history and bounds."
