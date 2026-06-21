# ==========================================
# 第一阶段：编译 Go 代码
# ==========================================
FROM golang:1.26-alpine AS builder

# 设置 Go 代理（国内加速）
ENV GOPROXY=https://goproxy.cn,direct

# 把整个项目复制进容器（因为 grpcserver 依赖 ../proto）
WORKDIR /app
COPY . /app

# 进入 grpcserver 目录，下载依赖并编译
WORKDIR /app/grpcserver
RUN go mod download
# CGO_ENABLED=0：静态编译，不依赖 Linux 动态库
# GOOS=linux：目标系统 Linux
RUN CGO_ENABLED=0 GOOS=linux go build -o /grpcserver .

# ==========================================
# 第二阶段：最小运行镜像
# ==========================================
FROM alpine:3.21

# 只复制编译好的二进制文件，不要源码
COPY --from=builder /grpcserver /grpcserver

# 告诉外界：这个容器监听 50051 端口
EXPOSE 50051
EXPOSE 9100

# 启动命令
CMD ["/grpcserver"]
