/*
	httpserver — 无状态
	职责：
	  1. 提供前端静态页面（HTML / CSS / JS）
	  2. 接收前端投票请求  POST /api/vote   →  转发给 grpcserver
	  3. 接收前端撤销请求  POST /api/unvote   →  转发给 grpcserver
      4. 返回当前投票结果  GET  /api/results  →  从 grpcserver 查询
	具体投票，撤票逻辑由 grpcserver 处理。
*/

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	pb "ieg-IF/proto/pb"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Prometheus 指标
var httpRequests = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "httpserver_requests_total",
		Help: "HTTP 请求总数（按路径和状态码）",
	},
	[]string{"path", "status"},
)

// 注册 Prometheus 指标
func initMetrics() {
	prometheus.MustRegister(httpRequests)
	// 初始化所有 label，确保指标在所有 Pod 上都从 0 开始显示
	for _, p := range []string{"/api/vote", "/api/unvote"} {
		for _, s := range []string{"ok", "error"} {
			httpRequests.WithLabelValues(p, s).Add(0)
		}
	}
}

// httpVoteReq 前端 JSON 请求体
type httpVoteReq struct {
	TopicIDs []string `json:"topic_ids"`
	VoterID  string   `json:"voter_id"`
}

// httpVoteResp 投票接口返回
type httpVoteResp struct {
	Success     bool           `json:"success"`
	Message     string         `json:"message"`
	Votes       map[string]int `json:"votes"`
	VotedTopics []string       `json:"voted_topics"`
}

// httpUnvoteReq 撤销投票请求体
type httpUnvoteReq struct {
	VoterID string `json:"voter_id"`
}

// httpUnvoteResp 撤销投票接口返回
type httpUnvoteResp struct {
	Success bool           `json:"success"`
	Message string         `json:"message"`
	Votes   map[string]int `json:"votes"`
}

// httpResultsResp 结果查询接口返回
type httpResultsResp struct {
	Votes map[string]int `json:"votes"`
}

// Server 结构体, 持有下游gRPC调用所需连接与客户端实例
type Server struct {
	grpcClient pb.VoteServiceClient // 调用 grpcserver 的客户端
	grpcConn   *grpc.ClientConn     // gRPC 连接，用于关闭
}

// HandleVote 投票请求转发，处理 POST /api/vote
func (s *Server) HandleVote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "仅支持 POST 请求", http.StatusMethodNotAllowed)
		return
	}

	// 解析前端 JSON
	var req httpVoteReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, httpVoteResp{
			Success: false,
			Message: "请求格式错误",
		})
		return
	}

	if len(req.TopicIDs) == 0 {
		writeJSON(w, http.StatusBadRequest, httpVoteResp{
			Success: false,
			Message: "请至少选择一个话题",
		})
		return
	}

	// ---------- 关键：通过 gRPC 调用 grpcserver ----------
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	grpcResp, err := s.grpcClient.Vote(ctx, &pb.VoteRequest{
		TopicIds: req.TopicIDs,
		VoterId:  req.VoterID,
	})
	if err != nil {
		log.Printf("[ERROR] gRPC Vote 失败: %v", err)
		httpRequests.WithLabelValues("/api/vote", "error").Inc()
		writeJSON(w, http.StatusInternalServerError, httpVoteResp{
			Success: false,
			Message: "投票服务暂时不可用",
		})
		return
	}

	httpRequests.WithLabelValues("/api/vote", "ok").Inc()
	// gRPC 返回 int32，转成 int 给前端
	writeJSON(w, http.StatusOK, httpVoteResp{
		Success:     grpcResp.Success,
		Message:     grpcResp.Message,
		Votes:       int32MapToInt(grpcResp.Votes),
		VotedTopics: grpcResp.VotedTopics,
	})
}

// HandleResults 处理 GET /api/results
func (s *Server) HandleResults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "仅支持 GET 请求", http.StatusMethodNotAllowed)
		return
	}

	// 通过 gRPC 从 grpcserver 获取数据
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	grpcResp, err := s.grpcClient.GetResults(ctx, &pb.GetResultsRequest{})
	if err != nil {
		log.Printf("[ERROR] gRPC GetResults 失败: %v", err)
		writeJSON(w, http.StatusInternalServerError, httpResultsResp{
			Votes: map[string]int{},
		})
		return
	}

	writeJSON(w, http.StatusOK, httpResultsResp{
		Votes: int32MapToInt(grpcResp.Votes),
	})
}

// HandleUnvote 处理 POST /api/unvote
func (s *Server) HandleUnvote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "仅支持 POST 请求", http.StatusMethodNotAllowed)
		return
	}

	var req httpUnvoteReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, httpUnvoteResp{
			Success: false,
			Message: "请求格式错误",
		})
		return
	}

	if req.VoterID == "" {
		writeJSON(w, http.StatusBadRequest, httpUnvoteResp{
			Success: false,
			Message: "缺少 voter_id",
		})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	grpcResp, err := s.grpcClient.Unvote(ctx, &pb.UnvoteRequest{
		VoterId: req.VoterID,
	})
	if err != nil {
		log.Printf("[ERROR] gRPC Unvote 失败: %v", err)
		httpRequests.WithLabelValues("/api/unvote", "error").Inc()
		writeJSON(w, http.StatusInternalServerError, httpUnvoteResp{
			Success: false,
			Message: "撤销服务暂时不可用",
		})
		return
	}

	httpRequests.WithLabelValues("/api/unvote", "ok").Inc()
	writeJSON(w, http.StatusOK, httpUnvoteResp{
		Success: grpcResp.Success,
		Message: grpcResp.Message,
		Votes:   int32MapToInt(grpcResp.Votes),
	})
}

// int32MapToInt 将 proto 返回的 map[string]int32 转为 HTTP 需要的 map[string]int
func int32MapToInt(m map[string]int32) map[string]int {
	result := make(map[string]int, len(m))
	for k, v := range m {
		result[k] = int(v)
	}
	return result
}

// corsMiddleware 允许跨域访问
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		// 浏览器预检请求（OPTIONS），直接返回 204 表示放行
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loggingMiddleware 记录 HTTP 请求的方法、路径和来源 IP
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("[%s] %s %s", r.Method, r.URL.Path, r.RemoteAddr)
		next.ServeHTTP(w, r)
	})
}

// writeJSON 数据序列化为 JSON 写入 HTTP 响应
func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// findFrontend 自动查找 frontend 目录
func findFrontend() string {
	candidates := []string{
		filepath.Join("..", "frontend"),
		filepath.Join(".", "frontend"),
	}
	for _, dir := range candidates {
		abs, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			indexPath := filepath.Join(abs, "index.html")
			if _, err := os.Stat(indexPath); err == nil {
				return abs
			}
		}
	}
	fmt.Println("提示: 请确保 frontend 目录存在且包含 index.html")
	return ""
}

func main() {
	// 连接 grpcserver
	// K8s 部署时通过环境变量注入地址，本地开发不设则默认 localhost:50051
	grpcAddr := os.Getenv("GRPC_ADDR")
	if grpcAddr == "" {
		grpcAddr = "localhost:50051"
	}
	conn, err := grpc.NewClient(
		grpcAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatalf("连接 grpcserver (%s) 失败: %v", grpcAddr, err)
	}
	defer conn.Close() // 程序退出时关闭连接

	grpcClient := pb.NewVoteServiceClient(conn)
	log.Printf("已连接到 grpcserver: %s", grpcAddr)

	// HTTP 路由
	server := &Server{
		grpcClient: grpcClient,
		grpcConn:   conn,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/vote", server.HandleVote)
	mux.HandleFunc("/api/results", server.HandleResults)
	mux.HandleFunc("/api/unvote", server.HandleUnvote)
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	// 前端页面
	frontendDir := findFrontend()
	if frontendDir != "" {
		fs := http.FileServer(http.Dir(frontendDir))
		mux.Handle("/", fs)
		log.Printf("前端目录: %s", frontendDir)
	} else {
		log.Println("警告: 未找到 frontend 目录，API 仍可正常使用")
	}

	initMetrics()
	handler := loggingMiddleware(corsMiddleware(mux))

	// ---------- 启动 ----------
	addr := ":8080"
	log.Printf("httpserver 启动，监听 %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}
