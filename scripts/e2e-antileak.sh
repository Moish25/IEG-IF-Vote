#!/bin/sh

# 防漏测试，手动删除 grpcserver Pod


echo "===== E2E 防漏测试 ====="

BEFORE=$(wget -q -O- http://httpserver-service:8080/api/results 2>/dev/null)
echo "压测前: $BEFORE"

VOTER="e2e-antileak-$(date +%s)"
SUCCESS=0
FAIL=0
N=5000

echo ""
echo "发送 ${N} 个请求，请立刻手动执行 kubectl delete pod -l app=grpcserver"
for i in $(seq 1 $N); do
  wget -q -O /tmp/e2e_al_${i}.txt \
    --post-data="{\"topic_ids\":[\"game-1\"],\"voter_id\":\"al-$VOTER-$i\"}" \
    --header="Content-Type: application/json" \
    http://httpserver-service:8080/api/vote 2>/dev/null &
done
wait

# 统计
for i in $(seq 1 $N); do
  if grep -q '"success":true' /tmp/e2e_al_${i}.txt 2>/dev/null; then
    SUCCESS=$((SUCCESS + 1))
  else
    FAIL=$((FAIL + 1))
  fi
  rm -f /tmp/e2e_al_${i}.txt
done

echo ""
echo "===== 结果 ====="
echo "脚本统计成功: $SUCCESS"
echo "脚本统计失败: $FAIL"
echo "无响应: $((N - SUCCESS - FAIL))"

echo ""
echo "等待 grpcserver 恢复..."
for retry in $(seq 1 30); do
  AFTER=$(wget -q -O- http://httpserver-service:8080/api/results 2>/dev/null)
  [ -n "$AFTER" ] && break
  sleep 2
done
echo ""
echo "Redis 对比:"
echo "  压测前: $BEFORE"
echo "  压测后: $AFTER"
echo ""

