package tui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

// Language is a per-dashboard translation catalogue. English is the fallback.
type Language struct {
	messages map[string]string
}

var errLanguage = errors.New("--lang: expected auto, en or ru")

// ResolveLanguage gives an explicit selection precedence over the message locale.
func ResolveLanguage(choice string) (Language, error) {
	var english Language

	switch choice {
	case "auto":
		for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			if locale := os.Getenv(key); locale != "" {
				choice = locale

				break
			}
		}
	case "en", "ru":
	default:
		return english, errLanguage
	}

	code := strings.ToLower(choice)
	if index := strings.IndexAny(code, "_-.@"); index >= 0 {
		code = code[:index]
	}

	if code == "ru" {
		return Language{messages: russian()}, nil
	}

	return english, nil
}

// Russian reports whether Russian messages were selected.
func (lang Language) Russian() bool {
	return lang.messages != nil
}

// Text translates a fixed interface string, never device or certificate data.
func (lang Language) Text(key string) string {
	if translation, ok := lang.messages[key]; ok {
		return translation
	}

	return key
}

// Error keeps the original diagnostic for unknown failures.
func (lang Language) Error(err error) string {
	if lang.messages == nil {
		return err.Error()
	}

	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Время ожидания истекло"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "Соединение отклонено. Проверьте адрес и запуск прокси"
	case errors.Is(err, fs.ErrPermission):
		return "Недостаточно прав: " + err.Error()
	case errors.Is(err, fs.ErrNotExist):
		if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
			return "Не найдено: " + pathErr.Path
		}
	}

	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		if translated, ok := lang.messages[cause.Error()]; ok {
			return translated
		}
	}

	return err.Error()
}

func russian() map[string]string {
	return map[string]string{
		"server": "сервер", "client": "клиент",
		"Local USB":                          "Локальные USB",
		"Choose a workspace":                 "Выберите режим",
		"↑↓ select   Enter open   q quit":    "↑↓ выбор   Enter открыть   q выход",
		"Resize to %d×%d or larger · q quit": "Увеличьте терминал до %d×%d · q выход",
		"DEVICE / IDENTITY":                  "УСТРОЙСТВО / СЕРТИФИКАТ",
		"STATE":                              "СОСТОЯНИЕ",
		"Devices":                            "Устройства", "Exported": "Экспорт", "Remote": "Удалённые",
		"Ports": "Порты", "Certificates": "Сертификаты",
		"No local USB devices found":       "Локальные USB-устройства не найдены",
		"No devices bound to usbip-host":   "Нет устройств, привязанных к usbip-host",
		"No devices exported by this host": "Сервер не экспортирует устройства",
		"No imported USB devices":          "Нет подключённых USB-устройств",
		"No service certificates":          "Нет сертификатов сервиса",
		"%d of %d":                         "%d из %d", "Filter": "Фильтр",
		"Loading…":                                               "Загрузка…",
		"Could not load data · r retry":                          "Ошибка загрузки · r повторить",
		"No matches · Esc clear filter":                          "Ничего не найдено · Esc сбросить фильтр",
		"%s %s?  [y] Yes  [n] No":                                "%s %s?  [д] Да  [н] Нет",
		"Applying change…":                                       "Выполняется…",
		"Type to filter   Enter done   Esc clear":                "Введите запрос   Enter готово   Esc сбросить",
		"Esc cancel   Export disconnects the local driver":       "Esc отмена   Экспорт отключит локальный драйвер",
		"Esc cancel   This changes USB device access":            "Esc отмена   Изменится доступ к USB-устройству",
		"↑↓ move  Tab next  / find  r reload  Esc roles  q quit": "↑↓ выбор Tab далее / поиск r обнов. Esc роли q выход",
		"Local": "Локально", "Export": "Экспортировать", "Stop export": "Остановить экспорт",
		"Attach": "Подключить", "Detach": "Отключить", "Port %02d": "Порт %02d",
		"Exported %s":                            "Экспорт включён: %s",
		"Stopped exporting %s":                   "Экспорт остановлен: %s",
		"Attached %s to port %02d":               "Устройство %s подключено к порту %02d",
		"Detached port %02d":                     "Порт %02d отключён",
		"list local USB":                         "Список локальных устройств",
		"list remote USB":                        "Список удалённых устройств",
		"vhci_hcd controller not found":          "Контроллер vhci_hcd не найден",
		"no free vhci_hcd port":                  "Нет свободных портов vhci_hcd",
		"usb device not found":                   "USB-устройство не найдено",
		"usb hubs cannot be bound to usbip-host": "USB-концентраторы нельзя экспортировать",
		"usb device is not bound to usbip-host":  "Устройство не привязано к usbip-host",
		"list ports":                             "Список портов", "check": "Проверка",
		"Cannot read": "Ошибка чтения", "Unavailable": "Недоступно",
		"Expired": "Срок истёк", "Not yet valid": "Ещё не действует", "In date": "Действует",
		"Expires %s  ·  Issuer %s  ·  Serial %X": "До %s  ·  Издатель %s  ·  Номер %X",
		"USB device %04x:%04x":                   "USB-устройство %04x:%04x",
		"Device Available":                       "Доступно", "Device in Use": "Занято", "Device Error": "Ошибка устройства",
		"Port Available": "Порт свободен", "Port Initializing": "Инициализация",
		"Port in Use": "Порт занят", "Port Error": "Ошибка порта", "Unknown Status": "Неизвестно",
		"Unknown Speed": "Скорость неизвестна", "Wireless": "Беспроводное",
		"Low Speed(1.5Mbps)": "1,5 Мбит/с", "Full Speed(12Mbps)": "12 Мбит/с",
		"High Speed(480Mbps)": "480 Мбит/с", "Super Speed(5000Mbps)": "5 Гбит/с",
		"(Defined at Interface level)": "Класс задан интерфейсом",
		"Communications":               "Связь", "Human Interface Device": "Устройство ввода",
		"CDC Data": "Данные CDC", "Miscellaneous Device": "Прочее",
		"Vendor Specific Class": "Класс производителя", "unknown class": "класс неизвестен",
		"unknown subclass": "подкласс неизвестен", "Boot Interface Subclass": "Загрузочный интерфейс",
		"Abstract (modem)": "Модем", "unknown protocol": "протокол неизвестен",
		"Interface Association": "Объединение интерфейсов", "Mouse": "Мышь",
	}
}
