# 支付引导

用户需要充值或订阅时运行：

```bash
ccneed payment
# 也可使用 ccneed pay
```

命令只输出线上价格页 URL 和简短引导，不读取账号、不发起 HTTP 支付请求，也不生成二维码、checkout URL 或其他付款链接。用户在价格页完成后续操作。

宿主 Agent 已通过共享 `PostToolUse` Hook 接收成功的支付结果。Hook 会要求具备浏览器或打开链接能力的宿主直接打开固定价格页 URL。Hook 返回的是上下文提示，是否打开页面仍由宿主能力和权限决定；CLI 不调用 `open`、`xdg-open` 或其他本地浏览器命令。
