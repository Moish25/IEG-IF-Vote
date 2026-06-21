/* ==========================================
   IEG 技术分享会投票系统 — 主逻辑
   ========================================== */

// ---------- 话题数据 ----------
// 围绕 IEG 游戏后端开发 & AI 大模型两个方向，共 10 个话题
const TOPICS = [
  // ---- 游戏后端开发 ----
  {
    id: "game-1",
    name: "百万在线游戏的分布式架构演进",
    category: "game",
    tag: "游戏后端"
  },
  {
    id: "game-2",
    name: "游戏服务器热更新：不停服修复的工程实践",
    category: "game",
    tag: "游戏后端"
  },
  {
    id: "game-3",
    name: "大规模对局匹配系统的设计与优化",
    category: "game",
    tag: "游戏后端"
  },
  {
    id: "game-4",
    name: "游戏实时反外挂：从检测到对抗的系统设计",
    category: "game",
    tag: "游戏后端"
  },
  {
    id: "game-5",
    name: "游戏数据埋点与实时流处理管道",
    category: "game",
    tag: "游戏后端"
  },
  // ---- AI & 大模型 ----
  {
    id: "ai-1",
    name: "大模型驱动的游戏 NPC：从脚本对话到智能交互",
    category: "ai",
    tag: "AI 大模型"
  },
  {
    id: "ai-2",
    name: "AI 辅助游戏内容生产：自动关卡、剧情与数值设计",
    category: "ai",
    tag: "AI 大模型"
  },
  {
    id: "ai-3",
    name: "基于 LLM 的游戏智能客服与玩家行为分析",
    category: "ai",
    tag: "AI 大模型"
  },
  {
    id: "ai-4",
    name: "强化学习在游戏 AI 对手中的实战应用",
    category: "ai",
    tag: "AI 大模型"
  },
  {
    id: "ai-5",
    name: "多模态大模型与游戏美术管线的融合探索",
    category: "ai",
    tag: "AI 大模型"
  }
];

// ---------- 投票人标识 ----------
// 用 localStorage 持久化，刷新页面不会丢
function getVoterID() {
  var id = localStorage.getItem("voter_id");
  if (!id) {
    // 随机字符串 + 时间戳，保证唯一
    id = "v_" + Math.random().toString(36).slice(2, 10) + "_" + Date.now().toString(36);
    localStorage.setItem("voter_id", id);
  }
  return id;
}

// ---------- 常量 ----------
const API_BASE  = window.location.origin + "/api";
const POLL_MS   = 2000;   // 轮询间隔
const TOAST_MS  = 2500;   // Toast 显示时长

// ---------- 状态 ----------
const state = {
  votes: {},            // { topicId: count } — 由服务端数据驱动
  votedTopics: [],      // 当前用户已投票的话题 id 列表
  loading: false,
  pollTimer: null,
};

// ---------- DOM 缓存 ----------
const $ = (sel) => document.querySelector(sel);
const $$ = (sel) => document.querySelectorAll(sel);

const dom = {
  gameTopics:   $("#gameTopics"),
  aiTopics:     $("#aiTopics"),
  totalVotes:   $("#totalVotes"),
  leadingTopic: $("#leadingTopic"),
  loading:      $("#loadingOverlay"),
  toast:        $("#toast"),
};

// ---------- 工具函数 ----------
function escapeHTML(str) {
  const el = document.createElement("div");
  el.textContent = str;
  return el.innerHTML;
}

// ---------- Toast ----------
let toastTimer = null;

function showToast(message, type) {
  clearTimeout(toastTimer);
  dom.toast.textContent = message;
  dom.toast.className = "toast " + type + " show";
  toastTimer = setTimeout(function () {
    dom.toast.classList.remove("show");
  }, TOAST_MS);
}

// ---------- Loading ----------
function showLoading() {
  state.loading = true;
  dom.loading.classList.add("show");
}

function hideLoading() {
  state.loading = false;
  dom.loading.classList.remove("show");
}

// ---------- 排名计算 ----------
function getSortedTopics() {
  return TOPICS.slice().sort(function (a, b) {
    return (state.votes[b.id] || 0) - (state.votes[a.id] || 0);
  });
}

function getRankDisplay(topicId) {
  var sorted = getSortedTopics();
  var idx = -1;
  for (var i = 0; i < sorted.length; i++) {
    if (sorted[i].id === topicId) {
      idx = i;
      break;
    }
  }
  if (idx === -1) return { class: "", display: "-" };
  if (idx === 0) return { class: "top1", display: "🥇" };
  if (idx === 1) return { class: "top2", display: "🥈" };
  if (idx === 2) return { class: "top3", display: "🥉" };
  return { class: "", display: String(idx + 1) };
}

// ---------- 渲染 ----------
function renderTopicCard(topic) {
  var count  = state.votes[topic.id] || 0;
  var voted  = state.votedTopics.indexOf(topic.id) !== -1;
  var locked = state.votedTopics.length > 0;
  var rank   = getRankDisplay(topic.id);
  var tagCls = topic.category === "game" ? "game-tag" : "ai-tag";
  var checked = voted ? " checked" : "";
  var dis     = locked ? " disabled" : "";
  var votedCls = voted ? " voted" : "";

  return (
    '<div class="topic-card' + votedCls + '">' +
      '<div class="rank ' + rank.class + '">' + rank.display + '</div>' +
      '<div class="info">' +
        '<div class="topic-name">' + escapeHTML(topic.name) + '</div>' +
        '<span class="topic-tag ' + tagCls + '">' + topic.tag + '</span>' +
      '</div>' +
      '<div class="vote-section">' +
        '<span class="vote-count" id="count-' + topic.id + '">' + count + ' 票</span>' +
        '<input type="checkbox" class="topic-checkbox" data-topic-id="' + topic.id + '"' + checked + dis + '>' +
      '</div>' +
    '</div>'
  );
}

function renderAllTopics() {
  dom.gameTopics.innerHTML = TOPICS
    .filter(function (t) { return t.category === "game"; })
    .map(renderTopicCard)
    .join("");

  dom.aiTopics.innerHTML = TOPICS
    .filter(function (t) { return t.category === "ai"; })
    .map(renderTopicCard)
    .join("");
}

function bindCheckboxes() {
  $$(".topic-checkbox").forEach(function (cb) {
    cb.addEventListener("change", updateSubmitButton);
  });
}

function bindActionButtons() {
  $("#submitBtn").addEventListener("click", handleSubmit);
  $("#unvoteBtn").addEventListener("click", handleUnvote);
}

function updateSubmitButton() {
  var checked = $$(".topic-checkbox:checked");
  var locked = state.votedTopics.length > 0;
  if (locked) {
    $("#submitBtn").disabled = true;
    $("#actionHint").textContent = "您已投过票，如需修改请先撤销";
  } else {
    $("#submitBtn").disabled = checked.length === 0;
    $("#actionHint").textContent = checked.length > 0
      ? "已选 " + checked.length + " 个话题"
      : "请勾选你想要投票的话题（可多选）";
  }
}

function refreshActionBar() {
  var locked = state.votedTopics.length > 0;
  $("#submitBtn").style.display = locked ? "none" : "";
  $("#unvoteBtn").style.display = locked ? "" : "none";
  updateSubmitButton();
}

function render() {
  renderAllTopics();
  bindCheckboxes();
  updateStats();
  refreshActionBar();
}

function updateStats() {
  var total = 0;
  var maxVotes = 0;
  var leadingName = "--";

  TOPICS.forEach(function (t) {
    var v = state.votes[t.id] || 0;
    total += v;
    if (v > maxVotes) {
      maxVotes = v;
      leadingName = t.name;
    }
  });

  dom.totalVotes.textContent = String(total);

  if (maxVotes === 0) {
    dom.leadingTopic.textContent = "--";
  } else {
    dom.leadingTopic.textContent = leadingName.length > 12
      ? leadingName.slice(0, 12) + "..."
      : leadingName;
  }
}

// ---------- 票数动画 ----------
function animateCount(topicId) {
  var el = document.getElementById("count-" + topicId);
  if (!el) return;
  el.classList.add("just-voted");
  setTimeout(function () {
    el.classList.remove("just-voted");
  }, 600);
}

// ---------- 提交投票 ----------
function handleSubmit() {
  var checked = $$(".topic-checkbox:checked");
  if (checked.length === 0) {
    showToast("请至少选择一个话题", "error");
    return;
  }
  if (state.votedTopics.length > 0) {
    showToast("您已经投过票了，请先撤销再重新投", "error");
    return;
  }

  var topicIds = [];
  checked.forEach(function (cb) {
    topicIds.push(cb.dataset.topicId);
  });

  // 乐观更新
  state.votedTopics = topicIds;
  topicIds.forEach(function (tid) {
    state.votes[tid] = (state.votes[tid] || 0) + 1;
  });
  render();

  // 发送到后端
  sendVote(topicIds);
}

// ---------- 撤销投票 ----------
function handleUnvote() {
  if (state.votedTopics.length === 0) {
    showToast("您还没有投过票", "error");
    return;
  }
  if (!confirm("确定要撤销您的全部投票吗？撤销后可以重新投票。")) {
    return;
  }

  showLoading();

  fetch(API_BASE + "/unvote", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ voter_id: getVoterID() })
  })
    .then(function (resp) {
      if (!resp.ok) throw new Error("HTTP " + resp.status);
      return resp.json();
    })
    .then(function (result) {
      if (!result.success) {
        showToast(result.message || "撤销失败", "error");
        return;
      }
      // 成功：清掉本地记录
      state.votedTopics = [];
      localStorage.removeItem("voted_topics");
      // 用服务端返回的权威票数覆盖
      if (result.votes) {
        state.votes = result.votes;
      }
      render();
      showToast("撤销成功！您可以重新投票了", "success");
    })
    .catch(function (err) {
      console.error("撤销请求失败:", err);
      showToast("网络异常，请稍后重试", "error");
    })
    .finally(function () {
      hideLoading();
    });
}

function sendVote(topicIds, retryCount) {
  retryCount = retryCount || 0;
  if (retryCount === 0) showLoading();

  fetch(API_BASE + "/vote", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      topic_ids: topicIds,
      voter_id: getVoterID()
    })
  })
    .then(function (resp) {
      if (!resp.ok) throw new Error("HTTP " + resp.status);
      return resp.json();
    })
    .then(function (result) {
      if (!result.success) {
        // "已投过"：上次请求实际成功了但回复丢了 → 用服务端数据恢复
        if (result.message.indexOf("已投过") !== -1) {
          state.votedTopics = result.voted_topics || [];
          if (result.votes) state.votes = result.votes;
          localStorage.setItem("voted_topics", JSON.stringify(state.votedTopics));
          render();
          showToast("投票成功！🎉", "success");
          return;
        }
        // 其他业务失败 → 回滚
        state.votedTopics = [];
        localStorage.removeItem("voted_topics");
        topicIds.forEach(function (tid) {
          state.votes[tid] = Math.max(0, (state.votes[tid] || 1) - 1);
        });
        render();
        showToast(result.message || "投票失败", "error");
        return;
      }
      // 成功
      if (result.votes) state.votes = result.votes;
      if (result.voted_topics) state.votedTopics = result.voted_topics;
      localStorage.setItem("voted_topics", JSON.stringify(state.votedTopics));
      render();
      showToast("投票成功！🎉", "success");
    })
    .catch(function (err) {
      console.error("投票请求失败:", err);
      // 网络故障 → 最多重试 3 次（指数退避 1s→2s→4s）
      if (retryCount < 3) {
        setTimeout(function () {
          sendVote(topicIds, retryCount + 1);
        }, Math.pow(2, retryCount) * 1000);
        return;
      }
      // 3 次全挂 → 回滚
      state.votedTopics = [];
      localStorage.removeItem("voted_topics");
      topicIds.forEach(function (tid) {
        state.votes[tid] = Math.max(0, (state.votes[tid] || 1) - 1);
      });
      render();
      showToast("网络异常，请稍后重试", "error");
    })
    .finally(function () {
      if (retryCount === 0 || retryCount >= 3) hideLoading();
    });
}

// ---------- 轮询 ----------
function fetchResults() {
  fetch(API_BASE + "/results")
    .then(function (resp) {
      if (!resp.ok) throw new Error("HTTP " + resp.status);
      return resp.json();
    })
    .then(function (result) {
      if (!result.votes) return;
      var oldJSON = JSON.stringify(state.votes);
      state.votes = result.votes;
      var newJSON = JSON.stringify(state.votes);
      // 仅在数据真正变化时重新渲染，减少 DOM 抖动
      if (oldJSON !== newJSON) {
        render();
      }
    })
    .catch(function (err) {
      // 静默失败，避免干扰用户
      console.debug("轮询失败:", err);
    });
}

function startPolling() {
  stopPolling();
  state.pollTimer = setInterval(fetchResults, POLL_MS);
}

function stopPolling() {
  if (state.pollTimer) {
    clearInterval(state.pollTimer);
    state.pollTimer = null;
  }
}

// ---------- 初始化 ----------
function init() {
  // 从 localStorage 恢复投票状态（刷新不丢）
  var saved = localStorage.getItem("voted_topics");
  if (saved) {
    try {
      state.votedTopics = JSON.parse(saved);
    } catch (e) {
      state.votedTopics = [];
    }
  }
  // 清理旧版本的 localStorage 数据
  localStorage.removeItem("voted_topic");

  bindActionButtons();
  render();
  fetchResults();    // 首次立即拉取服务端数据
  startPolling();    // 启动定时轮询
}

// 页面卸载时清理定时器
window.addEventListener("beforeunload", function () {
  stopPolling();
});

// 启动
init();
