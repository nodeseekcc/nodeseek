// Command seed fills an existing database with mock members, posts and
// replies for local development. All content is invented; provider and
// product names are fictional.
//
//	go run ./cmd/seed          # insert mock data (refuses if already seeded)
//	go run ./cmd/seed -clean   # remove everything created by the seeder
//
// Mock members use e-mail addresses ending in @mock.local and the password
// "mockpass".
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"nodeseek/internal/config"
	"nodeseek/internal/db"
	"nodeseek/internal/markdown"
)

const mockDomain = "@mock.local"

var users = []struct {
	name, bio string
	coin      int
}{
	{"小鸡快跑", "只想安静地吃鸡腿", 3800},
	{"深夜运维", "凌晨三点的报警短信是我的闹钟", 2600},
	{"月光宝盒", "收集各种小鸡", 1500},
	{"不吃香菜", "", 420},
	{"路由器猫", "家里的软路由比我还忙", 960},
	{"阿土仔", "", 130},
	{"码农老王", "Go / Rust / 偶尔 PHP", 2900},
	{"一只咸鱼", "躺平中", 60},
	{"晴天霹雳", "", 700},
	{"清风徐来", "测评爱好者，数据说话", 1800},
	{"北极熊", "冷静分析", 350},
	{"大橘为重", "猫奴 + 网络工程师", 1100},
	{"今天也要加油", "", 25},
	{"白菜价收", "专收闲置，诚信交易", 540},
	{"拼车小能手", "长期组织拼车", 820},
	{"热心网友", "", 280},
	{"柠檬不酸", "", 150},
	{"山间小路", "徒步 / 摄影 / 折腾服务器", 630},
	{"零号机", "", 90},
	{"老司机带带我", "", 210},
}

type seedPost struct {
	cat, title, body string
	replies          []string
	pinned, award    bool
	rotate           bool
	extra            int // additional generic replies
}

var posts = []seedPost{
	{cat: "daily", pinned: true, title: "【公告】本站测试数据说明，新人请先看这里",
		body: "欢迎来到本站！\n\n当前帖子与回复均为**模拟数据**，仅用于开发调试：\n\n1. 用户名、帖子内容均为虚构\n2. 文中出现的商家、产品名称均为虚构\n3. 可以随意回复、点赞、收藏测试功能\n\n有问题直接在本帖下方反馈。",
		replies: []string{"收到，先占个楼", "前排支持", "测试一下回复功能 :xhj001:", "请问签到在哪里？", "左侧栏就有签到入口", "感谢说明"}},
	{cat: "daily", rotate: true, title: "大家的第一台 VPS 是什么配置？",
		body: "突然想起来自己的第一台小鸡：单核 256M 内存，OpenVZ，跑个博客都卡。\n\n大家还记得自己的第一台吗？",
		replies: []string{"128M 内存的 OVZ，装个 LNMP 都要半天", "512M KVM，当时觉得好大", "学校机房的旧服务器算吗", "第一台就是 1C1G，被坑了一年的高价", "那会儿流量都是按 G 卖的", "256M 跑 WordPress 还开了缓存，居然挺稳"}, extra: 18},
	{cat: "daily", title: "周末在家折腾 homelab，电费爆了",
		body: "三台小主机 + 一台 NAS + 交换机，一个月电费多了一百多。\n\n准备把部分服务迁到云上，有没有一起算过账的？",
		replies: []string{"小主机待机功耗其实不高，主要是 NAS 硬盘", "我也是，最后只留了一台 N100", "电费 0.5 一度的话一年也还好", "云上的存储更贵，自己权衡", "装个智能插座先测一下每台功耗"}, extra: 6},
	{cat: "daily", title: "有没有人和我一样，买了小鸡就吃灰",
		body: "手上已经有七八台了，真正在用的只有两台。\n\n每次看到促销还是忍不住……",
		replies: []string{"你不是一个人", "吃灰也是一种收藏 :xhj005:", "建议出给有需要的人", "我是买了就开始想跑什么，最后跑了个探针", "收藏癖晚期", "+1，全都在跑探针"}, extra: 12},
	{cat: "daily", title: "今天签到抽到了 5 个鸡腿",
		body: "连续签到第 30 天，终于有一次手气好的。",
		replies: []string{"恭喜恭喜", "我每天都是 1 个", "欧皇", "羡慕"}, extra: 3},
	{cat: "tech", award: true, rotate: true, title: "分享一个用 Caddy 做多站点反代的配置模板",
		body: "最近把 Nginx 换成了 Caddy，自动证书真的省心。分享一下我的配置：\n\n```caddyfile\n{\n    email admin@example.com\n}\n\nblog.example.com {\n    reverse_proxy 127.0.0.1:8080\n    encode gzip zstd\n}\n\napi.example.com {\n    reverse_proxy 127.0.0.1:9000 {\n        header_up X-Real-IP {remote_host}\n    }\n}\n```\n\n要点：\n\n- 证书自动申请和续期\n- `encode` 开启压缩\n- 需要真实 IP 时记得传 header",
		replies: []string{"收藏了，正准备迁移", "Caddy 的配置确实比 Nginx 简洁很多", "请问高并发下性能怎么样？", "日常小站完全够用，极限压测还是 Nginx 强一点", "补充：可以用 `import` 复用公共片段", "感谢分享，已加鸡腿", "证书申请失败的话检查一下 80 端口有没有被占"}, extra: 8},
	{cat: "tech", title: "WireGuard 组网后内网互通，但是访问不了对端局域网",
		body: "两台机器 WireGuard 已经握手成功，可以互相 ping 通隧道 IP。\n\n但是 A 访问不了 B 后面的 192.168.2.0/24 网段，`AllowedIPs` 已经加了。还需要配什么？",
		replies: []string{"B 上开了 ip_forward 吗", "还要在 B 上做 NAT 或者在 B 的局域网网关加回程路由", "`sysctl -w net.ipv4.ip_forward=1`", "检查一下 B 的防火墙 FORWARD 链", "解决了！确实是没开转发，感谢各位", "建议把 sysctl 写进配置文件，不然重启就没了"}},
	{cat: "tech", title: "Docker 日志把硬盘塞满了，怎么限制？",
		body: "一台 20G 硬盘的小鸡，跑了几个容器，过几天就满了，查了一下全是容器日志。",
		replies: []string{"`/etc/docker/daemon.json` 里配置 `log-opts`，max-size 和 max-file", "compose 里也可以单独为每个服务配置 logging", "改完要重建容器才生效", "`docker system prune` 也可以定期跑一下", "感谢，已经设置成 10m * 3 了"}, extra: 4},
	{cat: "tech", title: "求推荐轻量的服务器监控方案",
		body: "机器不多，七八台，不想上 Prometheus 全家桶。\n\n需求：CPU/内存/流量监控 + 掉线告警（最好能推 Telegram）。",
		replies: []string{"各种开源探针都可以，部署很简单", "Uptime 类工具 + 简单的 agent 足够了", "我自己写了个脚本 + cron，推送到 TG 机器人", "流量统计可以用 vnstat", "八台机器上 Prometheus 其实也不重", "探针 + TG 告警，用了两年很稳定"}, extra: 7},
	{cat: "tech", title: "SSH 被爆破了，日志里每天上万条失败记录",
		body: "刚开的机器，一天之内 `auth.log` 里全是失败登录。有必要处理吗？",
		replies: []string{"改端口 + 禁用密码登录，只用密钥", "fail2ban 装上", "只要是密钥登录就无所谓，日志看着烦而已", "可以只允许特定 IP 登录 22 端口", "改了端口之后基本就清净了", "别用 root 直接登录"}, extra: 10},
	{cat: "tech", title: "PostgreSQL 和 MySQL，个人项目该选哪个？",
		body: "准备写个小项目，数据量不大，纠结数据库选型。",
		replies: []string{"无脑 PG", "看你熟悉哪个，个人项目差别不大", "PG 的 JSONB 很好用", "MySQL 资料多，遇到问题好搜", "数据量小的话 SQLite 也行", "PG +1，扩展生态很强"}, extra: 9},
	{cat: "info", rotate: true, title: "「云栈主机」年付特价补货，1C1G 限量",
		body: "刚看到的消息，虚构商家「云栈主机」年付款补货：\n\n| 配置 | 流量 | 价格 |\n|---|---|---|\n| 1C1G 20G SSD | 1T/月 | 年付 99 |\n| 2C2G 40G SSD | 2T/月 | 年付 199 |\n\n库存不多，需要的自取。**（模拟数据，请勿当真）**",
		replies: []string{"已经没货了", "手慢无", "补货了几台，刚抢到", "这个价格还可以", "线路怎么样？", "普通线路，晚高峰一般", "等测评"}, extra: 6},
	{cat: "info", title: "「北极星网络」新机房上线，首月半价",
		body: "虚构商家「北极星网络」新开了一个机房，所有套餐首月五折，续费原价。\n\n看了一下 Looking Glass，延迟还行。",
		replies: []string{"首月优惠，续费原价，经典套路", "新机房一般会有点小问题，观望", "测速文件下载很快", "已经入了一台，跑跑看"}, extra: 3},
	{cat: "info", title: "某开源面板爆出高危漏洞，用的赶紧更新",
		body: "官方已经发布修复版本，涉及未授权访问。\n\n建议：\n\n1. 立即升级到最新版\n2. 面板不要直接暴露在公网\n3. 修改默认端口和入口",
		replies: []string{"感谢提醒，已更新", "面板还是放内网，用的时候走隧道", "幸好早就不用面板了", "这已经是今年第几次了", "已经被扫了，赶紧去检查一下"}, extra: 5},
	{cat: "info", title: "域名注册商「蓝鲸域名」续费涨价了",
		body: "收到邮件通知，.com 续费价格上调。有多个域名的可以考虑提前续费或者转出。",
		replies: []string{"涨了多少？", "大概涨了一成", "转出前注意锁定期", "域名越囤越多，续费压力好大"}, extra: 2},
	{cat: "review", award: true, title: "「云栈主机」1C1G 年付款简单测评",
		body: "入手了前几天的特价款，简单测一下。**（虚构商家，数据为示例）**\n\n**基础信息**\n\n- CPU：1 vCore\n- 内存：1G\n- 硬盘：20G SSD\n\n**硬盘 IO**\n\n```\n顺序读：约 900 MB/s\n顺序写：约 700 MB/s\n```\n\n**网络**\n\n晚高峰电信下载 30-50 Mbps，联通稍好，移动一般。\n\n**总结**：价格合适，适合建站和跑小服务。",
		replies: []string{"感谢测评", "IO 还不错", "晚高峰有点拉", "这个价位够用了", "CPU 有超售吗？", "跑了一下分，和同价位差不多", "已收藏，加鸡腿"}, extra: 5},
	{cat: "review", title: "家用 NAS 选购对比：成品 vs 自组",
		body: "用了半年成品 NAS，又自己组了一台，说说感受：\n\n- **成品**：开箱即用，系统省心，扩展性一般\n- **自组**：性价比高，可玩性强，需要折腾\n\n如果不想折腾，成品真的香。",
		replies: []string{"自组党路过", "成品的系统确实省心", "自组的功耗控制是个问题", "看需求，存照片的话成品够了", "我是成品 + 一台小主机跑 Docker"}, extra: 4},
	{cat: "review", title: "测试了几家对象存储的上传速度",
		body: "同一台机器，同一个 1GB 文件，分别上传到几家对象存储（名称略），结果差距挺大：\n\n- A：约 60 MB/s\n- B：约 35 MB/s\n- C：约 12 MB/s\n\n仅供参考，和机器所在地区关系很大。",
		replies: []string{"能说说是哪几家吗", "地区差异很大，参考价值有限", "多线程上传试过吗", "C 是不是限速了", "感谢分享数据"}, extra: 3},
	{cat: "trade", title: "【出】2C4G 小鸡一台，年付到明年底，带独立 IP",
		body: "虚构商家「海豚云」的机器，配置 2C4G 60G，月流量 2T，到期时间明年年底。\n\n价格私聊，可走中介。",
		replies: []string{"多少钱？", "已私信", "能测试一下吗？", "线路是什么？", "还在吗", "已出，感谢关注"}, extra: 2},
	{cat: "trade", title: "【收】大盘鸡一台，500G 以上存储",
		body: "主要做备份用，对 CPU 和线路没要求，预算年付 150 以内。",
		replies: []string{"这个预算有点难", "私信了", "可以看看前几天的促销", "我有一台 1T 的，预算要高一些", "顶一下"}, extra: 2},
	{cat: "trade", title: "【出】闲置域名几个，短双拼",
		body: "都是自己注册的，到期时间在明年，转让价格便宜，有意私聊。",
		replies: []string{"有哪些？", "可以发个列表吗", "已私信", "顶"}},
	{cat: "carpool", title: "【拼车】流媒体会员家庭组，还差两位",
		body: "长期稳定车，按月付款，车主已开了一年多。\n\n需要的私聊。",
		replies: []string{"上车", "还有位置吗？", "已私信", "满了吗", "还差一位"}, extra: 2},
	{cat: "carpool", title: "【拼车】独服一台，分成 4 份，每份 2C4G",
		body: "准备租一台独服做虚拟化分给大家用，每人 2C4G 100G，均摊费用。\n\n车主负责维护，需要的报名。",
		replies: []string{"报名", "带宽怎么算？", "共享 1G 口", "+1", "多久起租？", "按季付"}, extra: 3},
	{cat: "promotion", title: "自己做的一个服务器到期提醒小工具，欢迎试用",
		body: "手上机器多了经常忘记续费，于是写了个小工具：\n\n- 录入到期时间\n- 到期前推送提醒\n- 支持多币种价格统计\n\n完全免费，欢迎提建议。",
		replies: []string{"支持一下", "能导出数据吗？", "下个版本加上", "界面挺清爽的", "建议支持自定义提醒天数"}, extra: 4},
	{cat: "promotion", title: "个人博客改版了，分享一些建站心得",
		body: "从动态博客换成了静态生成 + 对象存储，速度快了很多，维护成本也低了。\n\n文章里记录了迁移过程，有兴趣的可以看看。",
		replies: []string{"静态博客 yyds", "评论系统用的什么？", "用的自建的评论服务", "收藏了"}, extra: 2},
	{cat: "life", title: "程序员的颈椎病，大家都是怎么缓解的",
		body: "最近脖子疼得厉害，去医院说是颈椎问题。求分享经验。",
		replies: []string{"显示器抬高到视线水平", "每小时起来走走", "游泳很有用", "换了个好点的椅子，有改善", "早日康复", "定个闹钟提醒自己活动"}, extra: 8},
	{cat: "life", title: "晒晒你们的工作桌面",
		body: "刚整理好的桌面，双显示器 + 机械键盘，线材全部理好了。",
		replies: []string{"好整洁", "我的桌面像战场", "键盘什么轴？", "茶轴", "求显示器支架型号"}, extra: 5},
	{cat: "life", title: "冬天到了，大家那边下雪了吗",
		body: "这边今天下了第一场雪。",
		replies: []string{"南方表示没见过雪", "北方已经下了好几场", "好羡慕", "零下十几度了"}, extra: 4},
	{cat: "dev", title: "Go 写了个小工具，交叉编译的时候 CGO 报错",
		body: "本地 macOS 编译 Linux 版本，用到了 SQLite，报 CGO 相关错误。\n\n```\ncgo: C compiler \"gcc\" not found\n```",
		replies: []string{"换纯 Go 的 SQLite 驱动", "或者用 Docker 编译", "`CGO_ENABLED=0` 的话 SQLite 那个驱动就不行了", "换了纯 Go 驱动，解决了", "musl 交叉编译工具链也可以"}},
	{cat: "dev", title: "前端框架选型：个人项目用什么？",
		body: "做个后台管理页面，不想太重。",
		replies: []string{"原生 JS 也能写", "轻量框架就够了", "用你最熟的", "后台管理有很多现成模板", "htmx 了解一下"}, extra: 6},
	{cat: "dev", title: "分享：Redis 做简单限流的几种写法",
		body: "整理了一下常见的限流写法：\n\n1. **固定窗口**：`INCR` + `EXPIRE`，简单但有临界问题\n2. **滑动窗口**：有序集合记录时间戳\n3. **令牌桶**：Lua 脚本保证原子性\n\n```lua\nlocal n = redis.call('INCR', KEYS[1])\nif n == 1 then redis.call('EXPIRE', KEYS[1], ARGV[1]) end\nreturn n\n```",
		replies: []string{"实用，收藏", "固定窗口在小项目里足够了", "INCR 和 EXPIRE 不在一个原子操作里要注意", "所以用 Lua 包一下", "感谢分享"}, extra: 3},
	{cat: "photo-share", title: "周末爬山拍的日出",
		body: "凌晨四点出发，终于等到了。\n\n（图片略，测试数据）",
		replies: []string{"好美", "壁纸预定", "哪座山？", "早起的人有日出看"}, extra: 3},
	{cat: "photo-share", title: "晒一下我家的猫",
		body: "每天都趴在键盘上不让我工作。",
		replies: []string{"猫猫可爱", "橘猫吗", "大橘为重", "吸猫"}, extra: 5},
	{cat: "expose", title: "某虚构商家「快云」跑路了，大家注意",
		body: "**（模拟数据，商家为虚构）**\n\n官网已经打不开，工单无人回复，机器全部离线。\n\n买了年付的朋友可以尝试申请退款。",
		replies: []string{"又一个", "幸好只买了月付", "低价商家注意风险", "上周还在促销", "PayPal 付款的可以申请争议"}, extra: 4},
	{cat: "sandbox", title: "测试一下 Markdown 渲染",
		body: "# 一级标题\n\n**粗体** *斜体* ~~删除线~~ `行内代码`\n\n> 引用内容\n\n- 列表 1\n- 列表 2\n\n1. 有序 1\n2. 有序 2\n\n[链接](https://example.com)\n\n```js\nconsole.log('hello');\n```",
		replies: []string{"测试回复", "**粗体回复**", "> 引用测试\n\n回复内容", "`code`"}},
	{cat: "daily", title: "大家都是怎么备份数据的",
		body: "最近差点丢数据，吓出一身冷汗。现在想规划一下备份方案。",
		replies: []string{"3-2-1 原则", "本地 + 异地 + 冷备", "定时 rsync 到另一台机器", "对象存储 + 加密", "备份要定期测试恢复", "我用的增量备份工具，去重很省空间"}, extra: 14},
	{cat: "tech", title: "IPv6 only 的小鸡怎么访问 IPv4 网站",
		body: "买了一台纯 IPv6 的机器，很多网站访问不了。",
		replies: []string{"用 NAT64/DNS64", "套一层 WARP 类的方案", "有公共的 NAT64 服务", "或者走代理", "配好 DNS64 就行了"}, extra: 3},
	{cat: "daily", title: "年底了，晒晒今年的服务器支出",
		body: "算了一下今年在服务器、域名上的花销，自己都吓一跳。",
		replies: []string{"不敢算", "差不多一个月工资", "去年更多，今年克制了", "买了就是赚到", "建议记账"}, extra: 10},
	{cat: "tech", title: "求助：网站被 CC 攻击，小鸡 CPU 100%",
		body: "个人博客突然被打，CPU 一直满载。有什么低成本的防护方案？",
		replies: []string{"套 CDN", "开启限速", "先把源站 IP 藏起来", "Nginx limit_req 先顶一下", "静态化之后基本扛得住", "已套 CDN，恢复正常"}, extra: 5},
	{cat: "life", title: "推荐几本最近读过的书",
		body: "最近读了几本技术之外的书，感觉不错，大家也推荐一下？",
		replies: []string{"最近在读历史类的", "科幻小说推荐", "工作太忙没时间看书", "通勤路上听书", "求书单"}, extra: 3},
	{cat: "info", title: "多家主机商黑五活动汇总（模拟）",
		body: "整理了几家虚构商家的活动：\n\n- 「云栈主机」：年付 5 折\n- 「北极星网络」：首月 1 元\n- 「海豚云」：充值送余额\n\n持续更新。",
		replies: []string{"感谢汇总", "坐等更新", "海豚云的送余额能叠加吗", "首月 1 元的续费多少？", "已入两台", "钱包已经瘪了"}, extra: 20},
}

var generic = []string{
	"感谢分享", "学习了", "顶一下", "mark", "插眼", "好帖，收藏了", "前排", "支持一下",
	"同问", "+1", "有道理", "路过", "楼主好人", "围观", "蹲一个后续", "这个可以有",
	"受教了", "说得对", "绑定", "楼上说得对", "一样的问题", "已加鸡腿", "确实",
	"等一个大佬解答", "感谢楼主", "有点意思", "我也是这么想的", "已私信", "哈哈哈",
	"沙发", ":xhj001:", ":xhj005:", ":xhj010:", "顶顶顶", "坐等",
}

func main() {
	clean := flag.Bool("clean", false, "remove all mock data created by this command")
	flag.Parse()
	cfg := config.Load()
	ctx := context.Background()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	if *clean {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return cleanMock(ctx, tx) })
	} else {
		var n int
		pool.QueryRow(ctx, `SELECT count(*) FROM members WHERE email LIKE '%'||$1`, mockDomain).Scan(&n)
		if n > 0 {
			log.Fatalf("mock data already present (%d members); run with -clean first", n)
		}
		md, merr := markdown.New([]string{cfg.SiteHost}, 0)
		if merr != nil {
			log.Fatalf("markdown: %v", merr)
		}
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return seed(ctx, tx, md) })
	}
	if err != nil {
		log.Fatal(err)
	}
	// Drop cached statistics so the sidebar shows new numbers immediately.
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, Password: cfg.RedisPass, DB: cfg.RedisDB})
	rdb.Del(ctx, "cache:stats")
	rdb.Close()
}

func cleanMock(ctx context.Context, tx pgx.Tx) error {
	const mock = `SELECT id FROM members WHERE email LIKE '%@mock.local'`
	const mockPosts = `SELECT id FROM posts WHERE member_id IN (` + mock + `)`
	stmts := []string{
		`DELETE FROM notifications WHERE post_id IN (` + mockPosts + `) OR member_id IN (` + mock + `) OR commenter_id IN (` + mock + `)`,
		`DELETE FROM collections WHERE post_id IN (` + mockPosts + `) OR member_id IN (` + mock + `)`,
		`DELETE FROM comments WHERE post_id IN (` + mockPosts + `) OR member_id IN (` + mock + `)`,
		`DELETE FROM posts WHERE id IN (` + mockPosts + `)`,
		`DELETE FROM votes WHERE member_id IN (` + mock + `)`,
		`DELETE FROM members WHERE id IN (` + mock + `)`,
	}
	for _, s := range stmts {
		tag, err := tx.Exec(ctx, s)
		if err != nil {
			return fmt.Errorf("%s: %w", s, err)
		}
		log.Printf("%s → %d rows", strings.SplitN(s, " WHERE", 2)[0], tag.RowsAffected())
	}
	return nil
}

func seed(ctx context.Context, tx pgx.Tx, md *markdown.Renderer) error {
	rng := rand.New(rand.NewSource(20261213))
	hash, err := bcrypt.GenerateFromPassword([]byte("mockpass"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	now := time.Now()

	ids := make([]int64, len(users))
	for i, u := range users {
		joined := now.Add(-time.Duration(30+rng.Intn(900)) * 24 * time.Hour)
		email := fmt.Sprintf("mock%02d%s", i+1, mockDomain)
		if err := tx.QueryRow(ctx, `INSERT INTO members (name, email, password_hash, coin, stardust, bio, created_at, last_active_at)
			VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8) RETURNING id`,
			u.name, email, string(hash), u.coin, rng.Intn(40), u.bio, joined,
			now.Add(-time.Duration(rng.Intn(48*60))*time.Minute)).Scan(&ids[i]); err != nil {
			return fmt.Errorf("member %s: %w", u.name, err)
		}
	}

	nComments := 0
	for pi, p := range posts {
		author := ids[rng.Intn(len(ids))]
		// Spread posts over the last ~10 days, newest last.
		created := now.Add(-time.Duration(len(posts)-pi)*6*time.Hour - time.Duration(rng.Intn(300))*time.Minute)
		replies := append([]string{}, p.replies...)
		for i := 0; i < p.extra; i++ {
			replies = append(replies, generic[rng.Intn(len(generic))])
		}

		var postID int64
		if err := tx.QueryRow(ctx, `INSERT INTO posts (member_id, category, title, views, last_commenter_id, pinned, award, rotate,
			last_comment_at, created_at, updated_at) VALUES ($1,$2,$3,$4,$1,$5,$6,$7,$8,$8,$8) RETURNING id`,
			author, p.cat, p.title, 50+rng.Intn(3000)+len(replies)*40, p.pinned, p.award, p.rotate, created).Scan(&postID); err != nil {
			return fmt.Errorf("post %q: %w", p.title, err)
		}
		if _, err := insertComment(ctx, tx, md, postID, author, 0, p.body, created, rng.Intn(12)); err != nil {
			return err
		}

		at := created
		floor := 0
		var lastBy int64 = author
		names := map[int64]string{}
		for i, u := range users {
			names[ids[i]] = u.name
		}
		var prev int64 = author
		for _, text := range replies {
			floor++
			at = at.Add(time.Duration(1+rng.Intn(90)) * time.Minute)
			if at.After(now) {
				at = now.Add(-time.Duration(len(replies)-floor) * time.Minute)
			}
			by := ids[rng.Intn(len(ids))]
			if by == prev && rng.Intn(3) > 0 { // avoid long monologues
				by = ids[(rng.Intn(len(ids)-1)+1+indexOf(ids, by))%len(ids)]
			}
			// Occasionally reply to someone with an @mention.
			if floor > 1 && prev != by && rng.Intn(5) == 0 {
				text = "@" + names[prev] + " " + text
			}
			likes := 0
			if rng.Intn(4) == 0 {
				likes = 1 + rng.Intn(8)
			}
			if _, err := insertComment(ctx, tx, md, postID, by, floor, text, at, likes); err != nil {
				return err
			}
			tx.Exec(ctx, `UPDATE members SET n_comment=n_comment+1 WHERE id=$1`, by)
			lastBy, prev = by, by
			nComments++
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET comment_count=$2, next_floor=$3, last_floor=$4,
			last_comment_at=$5, last_commenter_id=$6 WHERE id=$1`, postID, floor+1, floor+1, floor, at, lastBy); err != nil {
			return err
		}
		tx.Exec(ctx, `UPDATE members SET n_post=n_post+1 WHERE id=$1`, author)

		// A few favourites so collection counts are not all zero.
		for i := 0; i < rng.Intn(4); i++ {
			who := ids[rng.Intn(len(ids))]
			tag, _ := tx.Exec(ctx, `INSERT INTO collections (member_id, post_id, created_at) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, who, postID, at)
			if tag.RowsAffected() > 0 {
				tx.Exec(ctx, `UPDATE posts SET collection_count=collection_count+1 WHERE id=$1`, postID)
				tx.Exec(ctx, `UPDATE members SET n_collection=n_collection+1 WHERE id=$1`, who)
			}
		}
	}
	log.Printf("seeded %d members, %d posts, %d replies (password for every mock member: mockpass)", len(users), len(posts), nComments)
	return nil
}

// insertComment stores one floor and up to `likes` like reactions from
// distinct mock members.
func insertComment(ctx context.Context, tx pgx.Tx, md *markdown.Renderer, postID, by int64, floor int, text string, at time.Time, likes int) (int64, error) {
	html, err := md.Render(text)
	if err != nil {
		return 0, fmt.Errorf("render %q: %w", text, err)
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO comments (post_id, member_id, floor, markdown, html, created_at)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, postID, by, floor, text, html, at).Scan(&id); err != nil {
		return 0, fmt.Errorf("comment: %w", err)
	}
	if likes > 0 {
		tag, err := tx.Exec(ctx, `INSERT INTO comment_reactions (comment_id, member_id, kind, created_at)
			SELECT $1, id, 'like', $3 FROM members WHERE email LIKE '%@mock.local' AND id <> $4 ORDER BY random() LIMIT $2`,
			id, likes, at, by)
		if err != nil {
			return 0, err
		}
		tx.Exec(ctx, `UPDATE comments SET like_count=$2 WHERE id=$1`, id, tag.RowsAffected())
	}
	return id, nil
}

func indexOf(s []int64, v int64) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return 0
}
