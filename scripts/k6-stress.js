// k6 高并发压测 — 每人独立 voter，随机 1~5 个话题

import http from 'k6/http';
import { Counter } from 'k6/metrics';

const TOPICS = ['game-1','game-2','game-3','game-4','game-5',
                 'ai-1','ai-2','ai-3','ai-4','ai-5'];

const counters = {};
TOPICS.forEach(t => {
  counters[t] = new Counter('topic_' + t.replace(/-/g, '_'));
});

export default function () {
  const count = Math.floor(Math.random() * 5) + 1;
  const picked = [];
  for (let i = 0; i < count; i++) {
    picked.push(TOPICS[Math.floor(Math.random() * 10)]);
  }
  const topicIds = [...new Set(picked)];
  topicIds.forEach(t => { counters[t].add(1); });

  var voterId = 'k6-' + Date.now() + '-' + Math.random().toString(36).slice(2, 8);
  var payload = JSON.stringify({ topic_ids: topicIds, voter_id: voterId });
  http.post('http://httpserver-service:8080/api/vote', payload,
    { headers: { 'Content-Type': 'application/json' } });
}

export function handleSummary(data) {
  var lines = [];

  // 性能摘要
  var reqs = data.metrics.http_reqs;
  var dur  = data.metrics.http_req_duration;
  var fail = data.metrics.http_req_failed;
  lines.push('');
  lines.push('===== 性能摘要 =====');
  lines.push('  总请求:    ' + reqs.values.count);
  lines.push('  QPS:       ' + Math.round(reqs.values.rate) + '/s');
  lines.push('  P95 延迟:  ' + Math.round(dur.values['p(95)']) + 'ms');
  lines.push('  失败率:    ' + (fail.values.rate * 100).toFixed(2) + '%');

  // 每个话题被选中次数
  lines.push('');
  lines.push('===== k6 统计选中次数 =====');
  TOPICS.forEach(t => {
    var m = data.metrics['topic_' + t.replace(/-/g, '_')];
    var val = (m && m.values && m.values.count) ? m.values.count : 0;
    lines.push('  ' + t + ': ' + val);
  });
  lines.push('');

  return { stdout: lines.join('\n') };
}
