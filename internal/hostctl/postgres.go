package hostctl

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const postgresVolume = "pg-data"

func managedPostgresService() map[string]any {
	return map[string]any{
		"image":          "postgres:17-alpine",
		"container_name": "remnabot-db",
		"restart":        "unless-stopped",
		"environment": map[string]any{
			"POSTGRES_USER":     "remnabot",
			"POSTGRES_PASSWORD": "remnabot",
			"POSTGRES_DB":       "remnabot",
		},
		"volumes": []any{postgresVolume + ":/var/lib/postgresql/data"},
		"healthcheck": map[string]any{
			"test":     []any{"CMD-SHELL", "pg_isready -U remnabot"},
			"interval": "5s",
			"timeout":  "5s",
			"retries":  10,
		},
	}
}

// ProvisionPostgres starts the managed database service. The caller controls
// migration and publishes the active database separately through bootstrap.
func (c *Controller) ProvisionPostgres(ctx context.Context) (string, error) {
	c.composeMu.Lock()
	locked := true
	unlock := func() {
		if locked {
			locked = false
			c.composeMu.Unlock()
		}
	}
	defer unlock()
	input, err := os.ReadFile(c.composeFile)
	if err != nil {
		return "", err
	}
	output, changed, err := managedPostgresCompose(input)
	if err != nil {
		return "", fmt.Errorf("правка compose: %w", err)
	}
	if err := c.checkManagedPostgresVolume(ctx, changed); err != nil {
		return "", err
	}
	// A Docker call separated inspection from execution. Refuse to continue
	// if an intervening change invalidated the checks above.
	current, err := os.ReadFile(c.composeFile)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(current, input) {
		return "", errors.New("compose изменился во время настройки PostgreSQL")
	}
	if changed {
		if err := c.writeCompose(output); err != nil {
			return "", fmt.Errorf("правка compose: %w", err)
		}
	}
	unlock()
	if err := c.runCompose(ctx, false, c.composeCmd("up -d --no-deps --no-recreate db")); err != nil {
		return "", err
	}
	if err := waitTCP(ctx, "db:5432", 60*time.Second); err != nil {
		return "", err
	}
	return PostgresDSN, nil
}

func (c *Controller) checkManagedPostgresVolume(ctx context.Context, adding bool) error {
	name := c.project + "_" + postgresVolume
	out, err := exec.CommandContext(ctx, "docker", "volume", "ls", "--filter", "name="+name, "--format", "{{.Name}}").Output()
	if err != nil {
		return fmt.Errorf("проверка тома PostgreSQL: %w", err)
	}
	for _, volume := range strings.Fields(string(out)) {
		if volume != name {
			continue
		}
		if adding {
			return errors.New("том pg-data уже существует вне compose")
		}
		out, err := exec.CommandContext(ctx, "docker", "volume", "inspect", "--format",
			`{{index .Labels "com.docker.compose.project"}}/{{index .Labels "com.docker.compose.volume"}}`, name).Output()
		if err != nil {
			return fmt.Errorf("проверка владельца тома PostgreSQL: %w", err)
		}
		if strings.TrimSpace(string(out)) != c.project+"/"+postgresVolume {
			return errors.New("существующий том pg-data не принадлежит этому проекту compose")
		}
		break
	}
	return nil
}

func managedPostgresCompose(input []byte) ([]byte, bool, error) {
	var document, trailing yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(input))
	if err := decoder.Decode(&document); err != nil {
		return nil, false, err
	}
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, false, errors.New("ожидался один документ compose")
	}
	var config map[string]any
	if err := document.Decode(&config); err != nil {
		return nil, false, err
	}
	if _, included := config["include"]; included {
		return nil, false, errors.New("compose включает внешние файлы; автоматическая настройка PostgreSQL недоступна")
	}
	services, _ := config["services"].(map[string]any)
	if _, ok := services["bot"].(map[string]any); !ok {
		return nil, false, errors.New("в compose нет сервиса bot")
	}
	volumes, _ := config["volumes"].(map[string]any)
	if volumes == nil && config["volumes"] != nil {
		return nil, false, errors.New("некорректное описание томов compose")
	}
	service := managedPostgresService()
	volume, hasVolume := volumes[postgresVolume]
	if db, exists := services["db"]; exists {
		if plain, ok := volume.(map[string]any); ok && len(plain) == 0 {
			volume = nil
		}
		if reflect.DeepEqual(db, service) && hasVolume && volume == nil {
			return input, false, nil
		}
		return nil, false, errors.New("сервис db или его том не управляется ботом")
	}
	if hasVolume {
		return nil, false, errors.New("имя тома pg-data уже занято")
	}

	root := document.Content[0]
	serviceNode := composeMappingValue(root, "services")
	if serviceNode == nil || serviceNode.Kind != yaml.MappingNode {
		return nil, false, errors.New("сервисы compose должны быть описаны в явном виде")
	}
	volumeNode := composeMappingValue(root, "volumes")
	switch {
	case volumeNode == nil && volumes != nil:
		return nil, false, errors.New("тома compose должны быть описаны в явном виде")
	case volumeNode == nil:
		volumeNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "volumes"}, volumeNode)
	case volumeNode.Tag == "!!null":
		volumeNode.Kind, volumeNode.Tag, volumeNode.Value = yaml.MappingNode, "!!map", ""
	case volumeNode.Kind != yaml.MappingNode:
		return nil, false, errors.New("тома compose должны быть описаны в явном виде")
	}
	var dbNode yaml.Node
	if err := dbNode.Encode(service); err != nil {
		return nil, false, err
	}
	serviceNode.Content = append(serviceNode.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "db"}, &dbNode)
	volumeNode.Content = append(volumeNode.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: postgresVolume},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"},
	)
	var rendered bytes.Buffer
	encoder := yaml.NewEncoder(&rendered)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return nil, false, err
	}
	return rendered.Bytes(), true, nil
}

func composeMappingValue(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}
