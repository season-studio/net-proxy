# Net Proxy

一个网络反向代理程序。程序的初始设计目标用于进行多个LLM服务的集成转发，以及对LLM请求和响应的报文进行修订，以适应各种基于LLM服务的客户端程序的需求。

# 基本用法

### 启动反向代理

```Shell
net-proxy  -c  <配置文件>
```

### 生成默认的配置

```Shell
net-proxy generate-config --file <配置文件>
```

# 配置参考

```YAML
# 配置文件参考
listen: :8080 # 指定监听的地址和端口，比如127.0.0.1:8000, :8080表示监听所有网卡的8080端口
read-timeout: 5m # 可选, 读取请求的超时时间 
write-timeout: 5m # 可选, 写入响应的超时时间
idle-timeout: 5m # 可选, 空闲连接的超时时间
logs: [] # 可选, 记录请求和应答的详细内容，可以由 request-header, request-body, response-header, response-body 这四个数据组合
log-level: info # 可选, 日志级别，支持 debug, info, warn, error

# 以下是路由配置
# 路由是由动作数组构成的，路由时会根据数组元素的顺序执行动作。
# 动作分为三类，匹配动作、子路由动作、行动动作。
# 匹配动作指的是路由要判断的内容，比如url的路径、body内容等。匹配动作前加not-表示对匹配结果取反。
# 子路由动作指的是一个嵌入的route数组，这是为了进行路由分支而设计的
# 行动动作指的是路由匹配后要最终执行的路由行为，比如转发给某个服务、模拟某个报文的应答等等。
# 路由总是顺序执行的，匹配动作只有通过了才会继续执行后续的动作，直到遇到一个行动动作为止。行动动作执行后路由结束。
# 如果一个子路由触发了行动动作，则上级路由的执行链路也会结束；反之，如果一个子路由没有匹配上，则会执行与它同级别的其他子路由。
route:
  - route:
    # 第1个分支，处理/v1/chat/completions的请求
    - match-url: /v1/chat/completions
    - route:
      # 第1.1个分支，将122B模型的调用转到ModelScope
      - match-json-body:
          model: "Qwen/Qwen3.5-122B-A10B"
      - to:
          url: "https://api-inference.modelscope.cn/v1/chat/completions"
          request-headers: # 表示转发的时候修改请求的header
            Authorization: "Bearer your-token-string"
    - route:
      # 第1.2个分支，将35B模型的调用转到内部服务器
      - match-json-body:
          model: "qwen36-35b-a3b-w4a8"
      - to:
          url: "http://127.0.0.1:8000/v1/chat/completions"
          proxy: # 演示通过SSH端口转发的代理访问服务
            type: ssh
            host: "服务地址"
            port: "2222"
            user: "user"
            auths:
              - type: publickey
                key-file: "~/.ssh/id_rsa"
                passphrase: ""
            forwards:
              - type: local-forward
                local: "127.0.0.1:8000"
                remote: "127.0.0.1:8000"
          modify-body: # 表示转发的时候修改请求的body
            - json: # 表示修改openai的chat/completions的请求体，其值就是要修改的内容
                chat_template_kwargs:
                  enable_thinking: false
          modify-response: # 表示转发收到应答后要修改应答的内容后再返回给请求方
            headers: # 表示修改应答的header，用一个map表示要修改的内容，key是header的名字，value是要修改成的值
              X-TEST: 1
              X-TEST2: good
            body: # 表示要修改的应答的body内容，用一个数组表示修改动作
              - normalize-openai-chat-completions: true # 表示进行openai的chat/completions的应答体的标准化处理，主要是把一些不规范的字段进行修正
    - route:
      # 兜底分支，返回错误
      - simulate:
          status: 404
          headers:
            Content-Type: "application/json; charset=utf-8"
            Transfer-Encoding: "chunked"
            Strict-Transport-Security: "max-age=15724800; includeSubDomains"
            Access-Control-Allow-Origin: "*"
            Access-Control-Allow-Credentials: "true"
            Access-Control-Allow-Methods: "OPTION,HEAD,GET,POST"
            Access-Control-Allow-Headers: "DNT,Keep-Alive,User-Agent,X-Requested-With,If-Modified-Since,Cache-Control,Content-Type,Range,Authorization"
            Access-Control-Max-Age: "1728000"
          body-text: |
            {"error":"unsupport model id"}

  - route:
    # 第2个分支，处理/v1/models的请求
    - match-url: /v1/models
    - simulate:
        status: 200
        headers:
          Content-Type: "application/json; charset=utf-8"
          Transfer-Encoding: "chunked"
          Strict-Transport-Security: "max-age=15724800; includeSubDomains"
          Access-Control-Allow-Origin: "*"
          Access-Control-Allow-Credentials: "true"
          Access-Control-Allow-Methods: "OPTION,HEAD,GET,POST"
          Access-Control-Allow-Headers: "DNT,Keep-Alive,User-Agent,X-Requested-With,If-Modified-Since,Cache-Control,Content-Type,Range,Authorization"
          Access-Control-Max-Age: "1728000"
        body-text: |
          {"object":"list","data":[{"id":"Qwen/Qwen3.5-122B-A10B","object":"","owned_by":"system","created":1772011504},{"id":"qwen35-35b-a3b-w4a8","object":"","owned_by":"system","created":1772011504}]}

```

# 构建方法

本工程使用go-task构建，当安装了go-task后，运行以下命令构建:

```Shell
task -t .\scripts\taskfile.yaml build
```
