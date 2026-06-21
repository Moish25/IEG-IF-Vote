package main

import (
	"context"
	"sync"
	"testing"

	pb "ieg-IF/proto/pb"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

var metricsOnce sync.Once

// 启动 miniredis
func setup(t *testing.T) (*voteServer, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})

	// 确保 N 个测试共享只注册一次指标
	metricsOnce.Do(initMetrics)

	return &voteServer{
		UnimplementedVoteServiceServer: pb.UnimplementedVoteServiceServer{},
		rdb:                            rdb,
	}, mr
}

// 首次投票成功、重复投票被拒
func TestVote_Success(t *testing.T) {
	s, _ := setup(t)

	// 第一次投票 — 成功
	resp, err := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"game-1", "ai-2"},
		VoterId:  "user-001",
	})
	if err != nil {
		t.Fatalf("调用 Vote 失败: %v", err)
	}
	if !resp.Success {
		t.Fatalf("首次投票应成功，但返回失败: %s", resp.Message)
	}
	if resp.Votes["game-1"] != 1 || resp.Votes["ai-2"] != 1 {
		t.Fatalf("票数应为 1，实际 game-1=%d ai-2=%d", resp.Votes["game-1"], resp.Votes["ai-2"])
	}
	if len(resp.VotedTopics) != 2 {
		t.Fatalf("voted_topics 应有 2 个，实际 %d", len(resp.VotedTopics))
	}

	// 同一个人再投 — 拒绝
	resp2, err := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"game-3"},
		VoterId:  "user-001",
	})
	if err != nil {
		t.Fatalf("调用 Vote 失败: %v", err)
	}
	if resp2.Success {
		t.Fatal("重复投票应被拒绝")
	}
}

// 空话题列表被拒绝
func TestVote_EmptyTopicIds(t *testing.T) {
	s, _ := setup(t)

	resp, err := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{},
		VoterId:  "user-001",
	})
	if err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	if resp.Success {
		t.Fatal("空话题列表应返回失败")
	}
}

// 空用户 id 被拒绝
func TestVote_EmptyVoterId(t *testing.T) {
	s, _ := setup(t)
	resp, err := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"game-1"},
		VoterId:  "",
	})
	if err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	if resp.Success {
		t.Fatal("空用户id应返回失败")
	}
}

// 非白名单话题被拒绝
func TestVote_InvalidTopic(t *testing.T) {
	s, _ := setup(t)

	resp, err := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"fake-topic"},
		VoterId:  "user-001",
	})
	if err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	if resp.Success {
		t.Fatal("非法话题应被拒绝")
	}
}

// 同一请求内话题重复被拒绝
func TestVote_DuplicateTopicsInOneRequest(t *testing.T) {
	s, _ := setup(t)

	resp, err := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"game-1", "game-1"},
		VoterId:  "user-001",
	})
	if err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	if resp.Success {
		t.Fatal("同一请求内话题重复应被拒绝")
	}
}

// 不同用户投票互不影响
func TestVote_MultipleUsers(t *testing.T) {
	s, _ := setup(t)

	// 两个不同的人分别投票
	resp1, _ := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"game-1"},
		VoterId:  "user-A",
	})
	resp2, _ := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"game-1", "ai-1"},
		VoterId:  "user-B",
	})

	if !resp1.Success || !resp2.Success {
		t.Fatal("两个不同用户应都能投票成功")
	}

	allVotes, _ := s.getAllVotes(context.Background())
	if allVotes["game-1"] != 2 {
		t.Fatalf("game-1 应有 2 票，实际 %d", allVotes["game-1"])
	}
	if allVotes["ai-1"] != 1 {
		t.Fatalf("ai-1 应有 1 票，实际 %d", allVotes["ai-1"])
	}
}

// 撤销后相关话题票数-1，可重新投票
func TestUnvote_Success(t *testing.T) {
	s, _ := setup(t)

	// 投票
	s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"game-1", "ai-1"},
		VoterId:  "user-001",
	})

	// 撤销
	resp, err := s.Unvote(context.Background(), &pb.UnvoteRequest{VoterId: "user-001"})
	if err != nil {
		t.Fatalf("撤销失败: %v", err)
	}
	if !resp.Success {
		t.Fatalf("撤销应成功，但返回失败: %s", resp.Message)
	}

	allVotes, _ := s.getAllVotes(context.Background())
	if allVotes["game-1"] != 0 {
		t.Fatalf("撤销后 game-1 应为 0，实际 %d", allVotes["game-1"])
	}
	if allVotes["ai-1"] != 0 {
		t.Fatalf("撤销后 ai-1 应为 0，实际 %d", allVotes["ai-1"])
	}

	// 撤销后可以重新投票
	resp2, _ := s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"ai-2"},
		VoterId:  "user-001",
	})
	if !resp2.Success {
		t.Fatal("撤销后应能重新投票")
	}
}

// 未参与投票用户撤销投票时被拒
func TestUnvote_NotVoted(t *testing.T) {
	s, _ := setup(t)

	resp, err := s.Unvote(context.Background(), &pb.UnvoteRequest{VoterId: "nobody"})
	if err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	if resp.Success {
		t.Fatal("没投过票的人撤销应失败")
	}
}

// 空用户id被拒绝撤销投票
func TestUnvote_EmptyVoterId(t *testing.T) {
	s, _ := setup(t)

	resp, err := s.Unvote(context.Background(), &pb.UnvoteRequest{VoterId: ""})
	if err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	if resp.Success {
		t.Fatal("空用户id撤销应返回失败")
	}
}

// Redis 无数据时返回空票数
func TestGetResults_Empty(t *testing.T) {
	s, _ := setup(t)

	resp, err := s.GetResults(context.Background(), &pb.GetResultsRequest{})
	if err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	if len(resp.Votes) != 0 {
		t.Fatalf("空 Redis 应返回空 votes，实际 %d", len(resp.Votes))
	}
}

// 票数与Redis内容一致
func TestGetResults_WithData(t *testing.T) {
	s, _ := setup(t)

	s.Vote(context.Background(), &pb.VoteRequest{
		TopicIds: []string{"game-1", "ai-1", "ai-2"},
		VoterId:  "user-x",
	})

	resp, err := s.GetResults(context.Background(), &pb.GetResultsRequest{})
	if err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	if resp.Votes["game-1"] != 1 || resp.Votes["ai-1"] != 1 || resp.Votes["ai-2"] != 1 {
		t.Fatalf("票数不匹配: %v", resp.Votes)
	}
}
