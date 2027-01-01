# Changelog · 更新日志

## 1.1.0 · 2027-01-01

### English

- Relay chat supports private voice and video calls with an online contact. Any member can start a full-screen room call alone. Members choose when to join. The layout adapts to one through six people. Use Chat to send text and files to a selected contact during the call. Participants can minimize, mute, switch cameras on or off and leave.
- Calls use WebRTC. Quick Delivery does not record them. Closing a room or reaching its expiry ends the call. Set `APP_STUN_SERVER` for calls and direct files. On restrictive networks, set `APP_TURN_URLS` and `APP_TURN_SECRET` together to enable optional TURN for calls only. TURN traffic falls outside the file quota and may incur separate provider charges.
- Relay uploads and downloads now run at the speed the network and server allow. File size, room storage, disk reserve and request limits still apply.
- Set `APP_MONTHLY_TRAFFIC_GB` and `APP_TRAFFIC_RESET_DAY` to change the shared upload and download budget. The default is 2,000 GB. The reset moves from the 4th to the 1st at 00:00 UTC+8. Changing either setting preserves current usage and history. At 80%, relay limits drop to 5 MB per file and 10 MB per room. At 100%, all rooms close and new rooms stay blocked until reset.

See the [upgrade instructions](README.md#monthly-traffic-settings) and [call configuration](README.md#stun-and-turn).

### 简体中文

- 中继聊天新增一对一语音和视频通话，可直接呼叫在线联系人。任何成员都可以独自发起全屏房间通话，其他成员自主加入。通话中可给所选成员发送消息和文件。画面按 1 至 6 人自动平铺，可最小化、静音、开关摄像头或退出。
- 通话使用 WebRTC，应用不录制通话。房间关闭或到期时通话结束。通话和直连文件均可选配 `APP_STUN_SERVER`。网络受限时，可同时设置 `APP_TURN_URLS` 和 `APP_TURN_SECRET`，仅为通话启用 TURN。TURN 服务商可能另行计费，这部分流量不计入文件配额。
- 中继上传和下载速度由网络和服务器负载决定。文件大小、房间容量、磁盘预留和请求频率限制继续生效。
- 可通过 `APP_MONTHLY_TRAFFIC_GB` 和 `APP_TRAFFIC_RESET_DAY` 调整中继上传与下载共用的月度配额。默认额度为 2,000 GB，重置时间由每月 4 日改为每月 1 日北京时间零点。修改配置保留当期用量和历史账本。用到 80% 时，中继单文件上限降至 5 MB、每房降至 10 MB。用尽后关闭所有房间并暂停新建，直到重置。

参阅[升级步骤](README.zh-CN.md#月流量设置)和[通话配置](README.zh-CN.md#stun-和-turn)。
