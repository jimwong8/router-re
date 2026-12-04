# IPTV 组播转 HTTP

把运营商的 IPTV 组播频道转成普通 HTTP 流，任何播放器（VLC、手机、电视盒子、
浏览器）都能直接打开。

## 为什么需要它

运营商的 IPTV 是这样发信号的：一个 RTP 流，通过 UDP 发到组播地址（比如
`239.1.1.1:5000`）。普通播放器打不开这种地址——它既不是 HTTP 也不是文件。
家用路由器的标准做法是跑一个 rtp2httpd 或 udpxy 做转换。iKuai 4.0 内置的是
rtp2httpd。

## 它怎么工作

```
运营商组播 (239.1.1.1:5000)
        │  一个订阅，不是每个观众一个
        ▼
   [ Relay ]  ← 去掉 RTP 头，留下 MPEG-TS 净荷
        │
   ┌────┼────┐
   ▼    ▼    ▼
 播放器A 播放器B 播放器C   ← 同一个 HTTP 流，各自独立读
```

三个设计决定，每个都有理由：

**惰性订阅**。没有观众时不订阅组播。否则一台路由器配了 50 个频道，
开机后会向交换机请求 50 份组播流，而没人看——那是白白占用带宽和 IGMP 表项。

**共享扇出**。N 个观众看同一个频道，只占一份组播订阅。每个观众拿到的是
自己的 channel，慢的那个丢包，不拖累快的。

**丢包而不是缓冲**。直播流晚了就没价值。给慢观众缓冲会让所有人都落后于
最慢的那个——那是点播的做法，不是直播的做法。

## 裸 TS 和 RTP 的判别

不同运营商封装不同：有的发裸 MPEG-TS，有的套一层 RTP 头。分辨方法不是配置
开关，是看首字节：

```
0x47              → 裸 MPEG-TS，原样转发
0b10xxxxxx        → RTP，剥掉 12 字节头（+CSRC，+扩展头）
其它              → 丢弃
```

为什么不给配置开关：猜错的时候每包多剥或少剥 12 字节，画面完全出不来，
而现象是“黑屏”而不是“配置错了”，排查会绕很远。看首字节是确定的。

## API

```
GET  /api/v1/iptv/config         读配置
POST /api/v1/iptv/config         保存并立即生效
GET  /api/v1/iptv/status         每个频道的运行状态
GET  /api/v1/iptv/stream/{name}  实际的流（无鉴权）
```

`stream` 端点不带 JWT 校验，因为播放器没法带 token。需要访问控制的话，
在外层（防火墙或反向代理）做。

### 配置示例

```json
{
  "listen": "0.0.0.0:7088",
  "idle_timeout_sec": 60,
  "channels": [
    { "name": "cctv1", "group": "239.1.1.1:5000", "iface": "eth1", "enabled": true },
    { "name": "cctv2", "group": "239.1.1.2:5000", "iface": "eth1", "enabled": false }
  ]
}
```

多 WAN 的机器上务必填 `iface`。留空时内核按路由表选网卡，而组播的路由
选择经常不是你想要的那条——症状是“配置保存成功但一直没画面”。

### 状态示例

```json
{
  "total_clients": 2,
  "relays": [{
    "channel": "cctv1",
    "running": true,
    "clients": 2,
    "packets": 152340,
    "bytes": 208372480,
    "dropped": 0,
    "last_error": ""
  }]
}
```

`dropped` 持续增长说明有观众跟不上（网络或播放器解码慢），不是服务端问题。

## 播放

```
http://<路由器地址>:7088/api/v1/iptv/stream/cctv1
```

VLC 直接“打开网络串流”粘这个地址。

## 验证方法

用 ffmpeg 造一个标准组播流（和运营商发的格式一样）：

```bash
ffmpeg -re -f lavfi -i testsrc=size=320x240:rate=25 \
  -c:v mpeg2video -b:v 800k -f mpegts -pkt_size 1316 \
  "udp://239.1.1.1:5000?ttl=1&localaddr=127.0.0.1"
```

然后拉流并检查是不是干净的 TS：

```bash
curl -s -m 3 -o /tmp/out.ts http://127.0.0.1:7088/api/v1/iptv/stream/cctv1
python3 -c "
d=open('/tmp/out.ts','rb').read(); n=len(d)//188
ok=sum(1 for i in range(0,len(d),188) if d[i]==0x47)
print(f'{ok}/{n} 个 188 字节块以 0x47 开头')"
```

全部对齐才说明 RTP 头剥离正确。有一个不对就是错位了。

RTP 封装的情况把 `-f mpegts` 换成 `-f rtp_mpegts` 再测一遍。

本机 lo 默认没有 MULTICAST 标志，用 lo 测试前先 `ip link set lo multicast on`。
真实环境走物理网卡没这个问题。
