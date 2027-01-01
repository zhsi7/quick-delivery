# Changelog · 更新日志

## 1.11.0 · 2027-01-01

> Supersedes `1.1.0`. The `1.1.0` tag and release are withdrawn in favor of `1.11.0`.

### English

- **Call connectivity fix:** Calls now prefer direct P2P connections (`iceTransportPolicy: "all"`) and automatically fall back to the configured TURN relay when direct candidate pairs fail. When no custom `APP_STUN_SERVER` is set, calls still use `stun.cloudflare.com:3478` by default so STUN candidate gathering works out of the box. Direct file transfer pages keep STUN opt-in.
- **Network recovery:** Private calls renegotiate (ICE restart with a new offer/answer and trickle ICE) when the connection fails or disconnects instead of dropping after a short timer. The server forwards caller re-offers and answers after the initial handshake without resetting the room-expiry deadline. Room (group) calls also restart ICE per peer and tolerate late or stale candidates during renegotiation without spurious error popups.
- Relay chat supports private voice and video calls with an online contact. Any member can start a full-screen room call alone. Members choose when to join. The layout adapts to one through six people. Use Chat to send text and files to a selected contact during the call. Participants can minimize, mute, switch cameras on or off and leave.
- Calls use WebRTC. Quick Delivery does not record them. Closing a room or reaching its expiry ends the call. On restrictive networks, set `APP_TURN_URLS` and `APP_TURN_SECRET` together to enable TURN relay fallback for calls (combine UDP, TCP and `turns:` TLS URLs). TURN traffic falls outside the file quota and may incur separate provider or bandwidth charges.
- Relay uploads and downloads run at the speed the network and server allow. File size, room storage, disk reserve and request limits still apply.
- Set `APP_MONTHLY_TRAFFIC_GB` and `APP_TRAFFIC_RESET_DAY` to change the shared upload and download budget. The default is 2,000 GB. The reset moves from the 4th to the 1st at 00:00 UTC+8. Changing either setting preserves current usage and history. At 80%, relay limits drop to 5 MB per file and 10 MB per room. At 100%, all rooms close and new rooms stay blocked until reset.

See the [upgrade instructions](README.md#monthly-traffic-settings) and [call configuration](README.md#stun-and-turn).

### 简体中文

- **通话连接修复**：音视频通话默认优先直连（`iceTransportPolicy: "all"`），直连候选地址无法连通时自动回退到配置的 TURN 服务器中继。未设置自定义 `APP_STUN_SERVER` 时，通话仍默认使用 `stun.cloudflare.com:3478`，开箱即可收集公网映射候选地址。直连文件页面的 STUN 仍保持按需开启。
- **断线恢复**：一对一通话遇到网络失败或中断时，主叫会自动发起 ICE 重启并重新交换 offer/answer 与候选地址，不再在短时定时器后直接挂断。服务端允许接通后的主叫重发 offer 并转发 answer，且不会缩短房间到期截止时间。房间（多人）通话同样支持按成员 ICE 重启，并忽略重连期间到达的过期候选地址，避免误报信令错误。
- 中继聊天支持一对一语音和视频通话，可直接呼叫在线联系人。任何成员都可以独自发起全屏房间通话，其他成员自主加入。通话中可给所选成员发送消息和文件。画面按 1 至 6 人自动平铺，可最小化、静音、开关摄像头或退出。
- 通话使用 WebRTC，应用不录制通话。房间关闭或到期时通话结束。跨手机流量或对称型 NAT 等受限网络时，建议同时设置 `APP_TURN_URLS` 和 `APP_TURN_SECRET` 开启 TURN 中继回退（可同时配置 UDP、TCP 和 `turns:` TLS 地址）。TURN 流量不计入文件配额，服务器或 TURN 服务商可能另行收取带宽费用。
- 中继上传和下载速度由网络和服务器负载决定。文件大小、房间容量、磁盘预留和请求频率限制继续生效。
- 可通过 `APP_MONTHLY_TRAFFIC_GB` 和 `APP_TRAFFIC_RESET_DAY` 调整中继上传与下载共用的月度配额。默认额度为 2,000 GB，重置时间由每月 4 日改为每月 1 日北京时间零点。修改配置保留当期用量和历史账本。用到 80% 时，中继单文件上限降至 5 MB、每房降至 10 MB。用尽后关闭所有房间并暂停新建，直到重置。

参阅[升级步骤](README.zh-CN.md#月流量设置)和[通话配置](README.zh-CN.md#stun-和-turn)。
