//go:build !none

package cmd

import (
	"bytes"
	"embed"
	"fmt"
	"os"

	"github.com/season-studio/net-proxy/common/alog"
	"github.com/spf13/cobra"
)

//go:embed default-config.yaml
var configTemplate embed.FS

// GenerateConfigCmd 返回 generate-config 命令
var GenerateConfigCmd = func() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "generate-config",
		Short: "生成默认配置文件",
		Long:  "在指定的文件路径生成默认的配置文件",
		RunE: func(cmd *cobra.Command, args []string) error {
			filePath, _ := cmd.Flags().GetString("file")
			if filePath == "" {
				return fmt.Errorf("必须指定 --file 参数")
			}

			// 从 embed 文件读取模板内容
			data, err := configTemplate.ReadFile("default-config.yaml")
			if err != nil {
				return fmt.Errorf("读取模板文件失败：%v", err)
			}

			// 组装扩展的描述信息
			bw := &bytes.Buffer{}
			bw.Write(data)
			bw.WriteString("\n\n# 可用的匹配动作如下:\n")
			for k := range MapOfRouteLevel0 {
				bw.WriteString(fmt.Sprintf("#   %s\n", k))
			}
			bw.WriteString("\n\n# 可用的Request内容修改方法如下:\n")
			for k := range MapOfModifyRequestFn {
				bw.WriteString(fmt.Sprintf("#   %s\n", k))
			}
			bw.WriteString("\n\n# 可用的Response内容修改方法如下:\n")
			for k := range MapOfModifyResponseBodyFn {
				bw.WriteString(fmt.Sprintf("#   %s\n", k))
			}

			// 写入目标文件
			if err := os.WriteFile(filePath, bw.Bytes(), 0644); err != nil {
				return fmt.Errorf("写入文件失败：%v", err)
			}

			alog.Infof("配置文件已生成：%s", filePath)
			return nil
		},
	}
	cmd.Flags().StringP("file", "f", "", "配置文件路径（必需）")
	cmd.MarkFlagRequired("file")
	return cmd
}()
