package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Browser uploads are kept encrypted in DATA_DIR, never under a web-served
// directory. Old requests marked "web" may predate this store.
//
// В архив базы чеки не входят намеренно: оригинал уже отправлен админу в
// Telegram, файл до 12 МБ не уложится в строку архива, а архив уходит в чат
// бэкапов. Без файла кабинет показывает «только в Telegram».
func (a *App) p2pReceiptPath(id int64) string {
	if a.cfg == nil || a.cfg.DataDir == "" || id <= 0 {
		return ""
	}
	return filepath.Join(a.cfg.DataDir, "p2p_receipts", strconv.FormatInt(id, 10)+".enc")
}

func (a *App) saveP2PReceipt(id int64, data []byte) error {
	path := a.p2pReceiptPath(id)
	if path == "" || a.crypter == nil {
		return errors.New("receipt store unavailable")
	}
	sealed, err := a.crypter.Encrypt(data)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "receipt-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err = f.Chmod(0600); err == nil {
		_, err = f.WriteString(sealed)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp, path); err != nil {
		return fmt.Errorf("save receipt: %w", err)
	}
	return nil
}

func (a *App) readP2PReceipt(id int64) ([]byte, error) {
	path := a.p2pReceiptPath(id)
	if path == "" || a.crypter == nil {
		return nil, errors.New("receipt store unavailable")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > 16<<20 {
		return nil, errors.New("receipt too large")
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return a.crypter.Decrypt(string(sealed))
}

func (a *App) removeP2PReceipt(id int64) {
	if path := a.p2pReceiptPath(id); path != "" {
		_ = os.Remove(path)
	}
}

// pruneP2PReceipts убирает чеки заявок, которых нет в базе: после
// восстановления из более старого архива их файлы иначе лежали бы вечно.
func (a *App) pruneP2PReceipts(ctx context.Context) {
	st := a.storeRef()
	if st == nil || a.cfg == nil || a.cfg.DataDir == "" {
		return
	}
	dir := filepath.Join(a.cfg.DataDir, "p2p_receipts")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	removed := 0
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".enc")
		if !ok || e.IsDir() {
			continue
		}
		id, err := strconv.ParseInt(name, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		req, err := st.GetP2PRequest(ctx, id)
		if err != nil {
			a.log.Warn("чистка чеков переводов", "err", err)
			return
		}
		if req == nil {
			a.removeP2PReceipt(id)
			removed++
		}
	}
	if removed > 0 {
		a.log.Info("убраны чеки заявок, которых нет в базе", "count", removed)
	}
}
