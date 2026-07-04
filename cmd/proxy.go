package cmd

import (
	"crypto/sha256"
	"fmt"

	"github.com/blacknon/go-sshlib"
	"github.com/season-studio/net-proxy/common"
	"github.com/season-studio/net-proxy/common/alog"
	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v2"
)

func createSshProxy(cfg map[any]any) any {
	host, ok := cfg["host"].(string)
	if !ok {
		alog.Errorf("SSH 代理的 host 配置必须是 string 类型, 当前类型: %T", cfg["host"])
		return nil
	}
	port, ok := cfg["port"]
	if !ok {
		alog.Warn("使用默认的22端口作为SSH代理服务的端口")
		port = "22"
	}
	user, ok := cfg["user"].(string)
	if !ok {
		alog.Errorf("SSH 代理的 user 配置必须是 string 类型, 当前类型: %T", cfg["user"])
		return nil
	}

	auths := []ssh.AuthMethod{}
	authsCfg, _ := cfg["auths"].([]any)
	for _, item := range authsCfg {
		authCfg, ok := item.(map[any]any)
		if !ok {
			alog.Warnf("SSH 代理的 auth 配置必须是 map 类型, 当前类型: %T", item)
			continue
		}
		authType, _ := authCfg["type"]
		switch authType {
		case "password":
			pwd, ok := authCfg["password"].(string)
			if !ok {
				alog.Warnf("SSH 代理的 password auth 配置必须是 string 类型, 当前类型: %T", authCfg["password"])
				continue
			}
			auths = append(auths, ssh.Password(pwd))
		case "publickey":
			keyPath, ok := authCfg["key-file"].(string)
			if !ok {
				alog.Warnf("SSH 代理的 publickey auth 配置必须是 string 类型, 当前类型: %T", authCfg["key-path"])
				continue
			}
			passphrase, ok := authCfg["passphrase"].(string)
			if !ok {
				alog.Debugf("对密钥文件 %s 使用空的passphrase", keyPath)
				passphrase = ""
			}
			authMethod, err := sshlib.CreateAuthMethodPublicKey(common.NormalizePath(keyPath), passphrase)
			if err != nil {
				alog.Warnf("创建 SSH 代理的 publickey auth 失败: %v", err)
				continue
			}
			auths = append(auths, authMethod)
		}
	}
	if len(auths) == 0 {
		alog.Error("没有有效的 SSH 代理认证方式配置，无法创建 SSH 代理")
		return nil
	}

	proxyCon := &sshlib.Connect{
		AutoReconnect:         true,
		AutoReconnectInterval: 3,
		AutoReconnectMax:      10,
		SendKeepAliveMax:      30,
		SendKeepAliveInterval: 30,
	}

	alog.Debugf("连接SSH代理 --> %s@%s:%v", user, host, port)
	err := proxyCon.CreateClient(host, fmt.Sprint(port), user, auths)
	if err != nil {
		alog.Errorf("创建 SSH 代理连接失败: %v", err)
		return nil
	}
	alog.Debugf("SSH代理已建立 --> %s@%s:%v", user, host, port)

	if forwardsCfg, ok := cfg["forwards"].([]any); !ok {
		alog.Debug("没有配置有效的 SSH 代理的本地端口转发")
	} else {
		alog.Debugf("创建SSH代理端口映射 --> %s@%s:%v", user, host, port)
		for _, item := range forwardsCfg {
			fCfg, ok := item.(map[any]any)
			if !ok {
				alog.Warnf("SSH 代理的 local-forward 配置必须是 map 类型, 当前类型: %T", item)
				continue
			}
			fType, _ := fCfg["type"]
			local, _ := fCfg["local"]
			remote, _ := fCfg["remote"]
			if local == nil || remote == nil {
				alog.Warnf("SSH 代理的 local-forward 配置必须包含 local 和 remote 字段, 当前配置: %v", fCfg)
				continue
			}
			switch fType {
			case "remote-forward":
				err := proxyCon.TCPRemoteForward(fmt.Sprint(local), fmt.Sprint(remote))
				if err != nil {
					alog.Warnf("创建 SSH 代理的远程端口转发失败: %v", err)
					continue
				}
			default:
				err := proxyCon.TCPLocalForward(fmt.Sprint(local), fmt.Sprint(remote))
				if err != nil {
					alog.Warnf("创建 SSH 代理的本地端口转发失败: %v", err)
					continue
				}
			}
		}
		alog.Debugf("SSH代理端口映射已创建 --> %s@%s:%v", user, host, port)
	}

	return proxyCon
}

type TFnCreateProxy = func(map[any]any) any

var MapOfCreateProxyFn = map[string]TFnCreateProxy{
	"ssh": createSshProxy,
}

var mapProxy = map[string]any{}

func CreateProxy(value any) any {
	cfg, ok := value.(map[any]any)
	if !ok {
		alog.Errorf("代理配置必须是 map 类型, 当前类型: %T", value)
		return nil
	}

	id, ok := cfg["\x00\x1b\x00id"].(string)
	if !ok {
		alog.Debug("没有检测到代理ID的配置，重新生成代理ID")
		cfgBuf, err := yaml.Marshal(cfg)
		if err != nil {
			alog.Errorf("序列化代理配置失败: %v", err)
			return nil
		} else {
			id = fmt.Sprintf("%x", sha256.Sum256(cfgBuf))
			cfg["\x00\x1b\x00id"] = id
		}
	}

	proxy, ok := mapProxy[id]
	if ok {
		alog.Debugf("复用已创建的代理: %s", id)
		return proxy
	}

	// 嵌套生成代理
	subProxy, ok := cfg["proxy"]
	if ok {
		subProxy := CreateProxy(subProxy)
		if subProxy == nil {
			alog.Errorf("无法创建上级代理: %v", subProxy)
			return nil
		}
	}

	// 创建本代理
	fn, _ := MapOfCreateProxyFn[fmt.Sprint(cfg["type"])]
	if fn == nil {
		alog.Errorf("不支持的代理类型: %v", cfg["type"])
		return nil
	}
	proxy = fn(cfg)
	if proxy != nil {
		mapProxy[id] = proxy
	} else {
		alog.Errorf("无法创建代理: %s, %v", id, cfg)
	}
	return proxy
}
