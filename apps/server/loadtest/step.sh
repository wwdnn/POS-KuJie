#!/bin/sh
# Satu langkah ukur: step.sh <rate> <tag>. Butuh BASE_URL, STAFF_USER, STAFF_PASS, TABLE_ID. JSON ke $OUT.
OUT=${OUT:-/tmp/lt}; mkdir -p "$OUT"
PROFILE=step RATE=$1 DURATION=${DURATION:-60s} TAG=$2 k6 run --quiet --summary-export="$OUT/$2.json" "$(dirname "$0")/load.js" >"$OUT/$2.log" 2>&1
python3 - "$OUT/$2.json" "$2" <<'PY'
import json,sys
m=json.load(open(sys.argv[1]))['metrics']
g=lambda k,f: round(m[k][f],1)
print(sys.argv[2],'rps',g('http_reqs','rate'),'err%',round(m['app_errors']['value']*100,2),'drop',m.get('dropped_iterations',{}).get('count',0),*[f"{e}:p95={g('lat_'+e,'p(95)')}/p99={g('lat_'+e,'p(99)')}" for e in ('catalog','tracking','submit','pull')])
PY
