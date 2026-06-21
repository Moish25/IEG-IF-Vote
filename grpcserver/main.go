/*
	grpcserver — 无状态

	职责：
	  1. 接收 httpserver 发来的投票请求  Vote(topicID)    → INCR 到 Redis
	  2. 返回所有话题的当前票数        GetResults()      → 从 Redis 查询
	  3. Redis INCR 是原子操作，天然处理并发，不需要加锁
*/

package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	pb "ieg-IF/proto/pb"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

// Redis Hash 票数Key名，投票纪录Key前缀
const (
	redisHashKey = "votes"
)

// 合法话题白名单
var validTopics = map[string]bool{
	"game-1": true, "game-2": true, "game-3": true, "game-4": true, "game-5": true,
	"ai-1": true, "ai-2": true, "ai-3": true, "ai-4": true, "ai-5": true,
}

// Prometheus 指标定义
var (
	voteRequests = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "vote_requests_total",
			Help: "投票请求总数（按结果分组）",
		},
		[]string{"result"}, // Success / Duplicate / Invalid / Error
	)
	voteDuration = prometheus.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "vote_duration_seconds",
			Help:    "投票 Lua 脚本执行耗时",
			Buckets: prometheus.DefBuckets,
		},
	)
	unvoteRequests = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "unvote_requests_total",
			Help: "撤销请求总数（按结果分组）",
		},
		[]string{"result"}, // Success / NoVote / Invalid / Error
	)
)

// 注册 Prometheus 指标
func initMetrics() {
	prometheus.MustRegister(voteRequests, voteDuration, unvoteRequests)
	// 初始化所有 label，确保指标在所有 Pod 上都从 0 开始显示
	for _, r := range []string{"Success", "Duplicate", "Invalid", "Error"} {
		voteRequests.WithLabelValues(r).Add(0)
	}
	for _, r := range []string{"Success", "NoVote", "Invalid", "Error"} {
		unvoteRequests.WithLabelValues(r).Add(0)
	}
}

type voteServer struct {
	pb.UnimplementedVoteServiceServer
	rdb *redis.Client
}

// Lua投票脚本：EXISTS校验投票记录，HSET增加投票纪录，HINCRBY增加票数
// KEYS[1]: `voter:{id}`（投票人 Key）,KEYS[2]: `votes`（票数 Key）,ARGV: 话题ID列表
// 返回值格式 {code, message}
var voteScript = redis.NewScript(`
	if redis.call('EXISTS', KEYS[1]) == 1 then
		return {0, '您已经投过票了，请先撤销再重新投'}
	end
	for i = 1, #ARGV do
		redis.call('HSET', KEYS[1], ARGV[i], '1')
		redis.call('HINCRBY', KEYS[2], ARGV[i], 1)
	end
	return {1, '投票成功'}
`)

// Lua撤销脚本：EXISTS校验投票记录，HKEYS读取已投话题，HINCRBY扣减票数，DEL清空用户投票记录
// KEYS[1]: `voter:{id}`（投票人 Key）,KEYS[2]: `votes`（票数 Key）
// 返回值格式 {code, message}
var unvoteScript = redis.NewScript(`
	if redis.call('EXISTS', KEYS[1]) == 0 then
		return {0, '您还没有投过票，无需撤销'}
	end
	local voted = redis.call('HKEYS', KEYS[1])
	for i = 1, #voted do
		redis.call('HINCRBY', KEYS[2], voted[i], -1)
	end
	redis.call('DEL', KEYS[1])
	return {1, '撤销成功'}
`)

// Vote 处理投票请求
func (s *voteServer) Vote(ctx context.Context, req *pb.VoteRequest) (*pb.VoteResponse, error) {
	// 参数校验
	// 参数校验-未选择任务话题
	if len(req.TopicIds) == 0 {
		voteRequests.WithLabelValues("Invalid").Inc()
		return &pb.VoteResponse{Success: false, Message: "请至少选择一个话题"}, nil
	}
	// 参数校验-空用户id
	if req.VoterId == "" {
		voteRequests.WithLabelValues("Invalid").Inc()
		return &pb.VoteResponse{Success: false, Message: "缺少用户id"}, nil
	}
	// 参数校验-非白名单话题 + 同请求话题重复
	// 记录已出现话题
	seen := make(map[string]bool, len(req.TopicIds))
	// 收集合法不重复的话题
	clean := make([]string, 0, len(req.TopicIds))
	for _, tid := range req.TopicIds {
		if !validTopics[tid] {
			voteRequests.WithLabelValues("Invalid").Inc()
			return &pb.VoteResponse{Success: false, Message: "非法话题: " + tid}, nil
		}
		if seen[tid] {
			voteRequests.WithLabelValues("Invalid").Inc()
			return &pb.VoteResponse{Success: false, Message: "话题重复: " + tid}, nil
		}
		seen[tid] = true
		clean = append(clean, tid)
	}
	req.TopicIds = clean

	voterKey := "voter:" + req.VoterId

	//Lua 原子执行：检查 + 写投票纪录 + 加票
	args := make([]any, len(req.TopicIds))
	for i, tid := range req.TopicIds {
		args[i] = tid
	}

	start := time.Now()
	result, err := voteScript.Run(ctx, s.rdb, []string{voterKey, redisHashKey}, args...).Result()
	voteDuration.Observe(time.Since(start).Seconds())
	if err != nil {
		log.Printf("[ERROR] Lua 投票脚本执行失败: %v", err)
		voteRequests.WithLabelValues("Error").Inc()
		return &pb.VoteResponse{Success: false, Message: "投票服务内部错误"}, nil
	}

	// 解析 Lua 返回值: {int64(成功标志), string(消息)}
	arr, ok := result.([]any)
	if !ok || len(arr) < 2 {
		voteRequests.WithLabelValues("Error").Inc()
		return &pb.VoteResponse{Success: false, Message: "投票服务内部错误"}, nil
	}

	success := arr[0].(int64) == 1
	msg := arr[1].(string)

	// 重复投票
	if !success {
		voteRequests.WithLabelValues("Duplicate").Inc()
		votedTopics, _ := s.rdb.HKeys(ctx, voterKey).Result()
		allVotes, _ := s.getAllVotes(ctx)
		return &pb.VoteResponse{
			Success:     false,
			Message:     msg,
			Votes:       allVotes,
			VotedTopics: votedTopics,
		}, nil
	}

	voteRequests.WithLabelValues("Success").Inc()
	for _, tid := range req.TopicIds {
		log.Printf("[Vote] voter=%s 投了 %s", req.VoterId, tid)
	}

	// 投票结果封装
	allVotes, _ := s.getAllVotes(ctx)
	return &pb.VoteResponse{
		Success:     true,
		Message:     msg,
		Votes:       allVotes,
		VotedTopics: req.TopicIds,
	}, nil
}

// Unvote 处理撤销投票请求
func (s *voteServer) Unvote(ctx context.Context, req *pb.UnvoteRequest) (*pb.UnvoteResponse, error) {
	// 参数校验-空用户id
	if req.VoterId == "" {
		voteRequests.WithLabelValues("Invalid").Inc()
		return &pb.UnvoteResponse{Success: false, Message: "缺少用户id"}, nil
	}

	// 投票纪录Hash Key
	voterKey := "voter:" + req.VoterId

	result, err := unvoteScript.Run(ctx, s.rdb, []string{voterKey, redisHashKey}).Result()
	if err != nil {
		log.Printf("[ERROR] Lua 撤销脚本执行失败: %v", err)
		unvoteRequests.WithLabelValues("Error").Inc()
		return &pb.UnvoteResponse{Success: false, Message: "撤销服务内部错误"}, nil
	}

	arr, ok := result.([]any)
	if !ok || len(arr) < 2 {
		unvoteRequests.WithLabelValues("Error").Inc()
		return &pb.UnvoteResponse{Success: false, Message: "撤销服务内部错误"}, nil
	}

	success := arr[0].(int64) == 1
	msg := arr[1].(string)

	// 未投票却发送撤票请求
	if !success {
		unvoteRequests.WithLabelValues("NoVote").Inc()
		return &pb.UnvoteResponse{Success: false, Message: msg}, nil
	}

	unvoteRequests.WithLabelValues("Success").Inc()

	log.Printf("[Unvote] voter=%s 撤销了全部投票", req.VoterId)

	// 撤销投票结果封装
	allVotes, _ := s.getAllVotes(ctx)
	return &pb.UnvoteResponse{
		Success: true,
		Message: msg,
		Votes:   allVotes,
	}, nil
}

// GetResults 返回所有话题的票数快照
func (s *voteServer) GetResults(ctx context.Context, req *pb.GetResultsRequest) (*pb.GetResultsResponse, error) {
	allVotes, err := s.getAllVotes(ctx)
	if err != nil {
		log.Printf("[ERROR] Redis HGetAll 失败: %v", err)
		return &pb.GetResultsResponse{
			Votes: map[string]int32{},
		}, nil
	}

	return &pb.GetResultsResponse{
		Votes: allVotes,
	}, nil
}

// getAllVotes 从 Redis Hash 中读取全部话题的票数
func (s *voteServer) getAllVotes(ctx context.Context) (map[string]int32, error) {
	// HGETALL votes  — 返回 map[string]string
	raw, err := s.rdb.HGetAll(ctx, redisHashKey).Result()
	if err != nil {
		return nil, err
	}

	// Redis 返回值全为 string，转为 int32 供 proto 序列化
	result := make(map[string]int32, len(raw))
	for topic, val := range raw {
		n, parseErr := strconv.ParseInt(val, 10, 32)
		if parseErr != nil {
			continue // 忽略异常数据
		}
		result[topic] = int32(n)
	}
	return result, nil
}

// ==========================================
// 3. 入口
// ==========================================

func main() {
	// 连接 Redis
	// K8s 部署时通过环境变量注入地址，本地开发不设则默认 localhost:6379
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}

	rdb := redis.NewClient(&redis.Options{
		Addr: redisAddr,
		DB:   0, // 默认 0 号数据库
	})

	// 确认 Redis 连通情况
	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("连接 Redis (%s) 失败: %v", redisAddr, err)
	}
	log.Printf("已连接到 Redis: %s", redisAddr)

	svc := &voteServer{rdb: rdb}

	// 注册 Prometheus 指标
	initMetrics()

	// 启动 /metrics HTTP 服务
	go func() {
		http.Handle("/metrics", promhttp.Handler())
		log.Printf("metrics 端点启动，监听 :9100")
		if err := http.ListenAndServe(":9100", nil); err != nil {
			log.Fatalf("metrics 服务启动失败: %v", err)
		}
	}()

	// 启动 gRPC
	grpcServer := grpc.NewServer()
	pb.RegisterVoteServiceServer(grpcServer, svc)
	reflection.Register(grpcServer)

	addr := ":50051"
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("监听 %s 失败: %v", addr, err)
	}

	log.Printf("grpcserver 启动，监听 %s", addr)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}
