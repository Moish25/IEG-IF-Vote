#!/bin/sh
echo "===== k6 高并发压测 ====="

# 压测前
BEFORE=$(wget -q -O- http://httpserver-service:8080/api/results)
echo "--- 压测前 Redis ---"
echo "$BEFORE" | sed 's/,/,\n  /g'

# 跑 k6
echo ""
echo "--- 压测: 20000 VUs / 30s ---"
K6_OUT=$(k6 run -u 20000 -d 30s /script/k6-stress.js 2>&1)
echo "$K6_OUT"

# 压测后
AFTER=$(wget -q -O- http://httpserver-service:8080/api/results)
echo ""
echo "--- 压测后 Redis ---"
echo "$AFTER" | sed 's/,/,\n  /g'

# 解析 k6 统计的选中次数
echo ""
echo "===== 票数对比 ====="
echo "$K6_OUT" | awk -v before_json="$BEFORE" -v after_json="$AFTER" '
/^===== k6.*统计/ { in_k6=1; next }
/^$/ || /^[[:space:]]*$/ { in_k6=0 }
in_k6 && /:/ {
  split($0, kv, ":")
  gsub(/ /, "", kv[1])
  # topic_game_1 → game-1
  key = kv[1]; gsub(/_/, "-", key); sub(/^topic-/, "", key)
  k6_count[key] = int(kv[2])
}
END {
  split("game-1,game-2,game-3,game-4,game-5,ai-1,ai-2,ai-3,ai-4,ai-5", pool, /,/)
  printf "%-10s %8s %8s %8s %8s  %s\n", "Topic", "Before", "K6Sel", "Expected", "Actual", "Result"
  for(i=1; i<=length(pool); i++) {
    t=pool[i]
    bv=parse(t, before_json)
    av=parse(t, after_json)
    sel=k6_count[t]+0
    expected = bv + sel
    ok = (av == expected) ? "OK" : "DIFF"
    printf "%-10s %8d %8d %8d %8d  %s\n", t, bv, sel, expected, av, ok
  }
}

function parse(topic, json, arr, i, kv) {
  gsub(/^.*"votes":\{/, "", json)
  gsub(/\}.*$/, "", json)
  gsub(/["]/, "", json)
  split(json, arr, /,/)
  for(i in arr) {
    split(arr[i], kv, /:/)
    if(kv[1] == topic) return int(kv[2])
  }
  return 0
}'
