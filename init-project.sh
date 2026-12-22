#!/usr/bin/env bash
set -e

# SiteCraft Starter Kit Interactive Initializer
# Запуск: ./init-project.sh
# Также поддерживаются аргументы: ./init-project.sh [--name="..."] [--preset="..."] [--theme="..."]

# Цвета для красивого вывода в терминале
BOLD="\033[1m"
GREEN="\033[0;32m"
CYAN="\033[0;36m"
YELLOW="\033[1;33m"
PURPLE="\033[0;35m"
RESET="\033[0m"

echo -e "${CYAN}${BOLD}"
echo "=========================================================="
echo "          ⚡ SiteCraft Interactive Initializer            "
echo "=========================================================="
echo -e "${RESET}"

# Значения по умолчанию
NAME=""
PRESET=""
THEME=""
PORT="8090"
ADMIN_PASS="admin123456"
AUTORUN=""

# Парсинг опциональных CLI аргументов (если переданы)
while [[ "$#" -gt 0 ]]; do
  case $1 in
    --name=*) NAME="${1#*=}" ;;
    --preset=*) PRESET="${1#*=}" ;;
    --theme=*) THEME="${1#*=}" ;;
    --port=*) PORT="${1#*=}" ;;
    --admin-email=*) ;; # legacy no-op: /admin uses password-only auth
    --admin-pass=*) ADMIN_PASS="${1#*=}" ;;
    --autorun) AUTORUN="yes" ;;
    -h | --help)
      echo "Использование: $0 [опции]"
      echo "  --name=<имя>         Имя исполняемого файла (по умолчанию: sitecraft-app)"
      echo "  --preset=<пресет>    Нишевый пресет из presets/*.json"
      echo "  --theme=<тема>       Дизайн-тема: legal, medical, auto, beauty, tech, dark"
      echo "  --port=<порт>        Порт сервера (по умолчанию: 8090)"
      echo "  --admin-pass=<пароль> Пароль администратора (минимум 8 символов)"
      echo "  --autorun            Автоматически запустить сервер после сборки"
      exit 0
      ;;
    *)
      echo "Неизвестный параметр: $1"; exit 1
      ;;
  esac
  shift
done

# ----------------------------------------------------
# 1. Интерактивный выбор ниши / пресета
# ----------------------------------------------------
if [ -z "$PRESET" ]; then
  echo -e "${BOLD}Выберите сферу деятельности сайта (пресет структуры и контента):${RESET}"
  PRESET_LIST=()
  for preset_file in presets/*.json; do
    [ -f "$preset_file" ] || continue
    preset_name="$(basename "$preset_file" .json)"
    PRESET_LIST+=("$preset_name")
  done

  if [ "${#PRESET_LIST[@]}" -eq 0 ]; then
    echo "Не найдено ни одного пресета в каталоге presets/"
    exit 1
  fi

  idx=1
  for preset_name in "${PRESET_LIST[@]}"; do
    echo -e "  ${GREEN}${idx})${RESET} ${CYAN}${preset_name}${RESET}"
    idx=$((idx + 1))
  done
  echo ""
  read -r -p "Введите номер [1-${#PRESET_LIST[@]}] (по умолчанию 1): " PRESET_CHOICE
  if [[ "$PRESET_CHOICE" =~ ^[0-9]+$ ]] && [ "$PRESET_CHOICE" -ge 1 ] && [ "$PRESET_CHOICE" -le "${#PRESET_LIST[@]}" ]; then
    PRESET="${PRESET_LIST[$((PRESET_CHOICE - 1))]}"
  else
    PRESET="${PRESET_LIST[0]}"
  fi
fi

# ----------------------------------------------------
# 2. Тема оформления (автоматически соответствует пресету, если не передана явно через аргументы)
# ----------------------------------------------------
if [ -z "$THEME" ]; then
  THEME="$PRESET"
fi

# ----------------------------------------------------
# 3. Имя бинарника / проекта
# ----------------------------------------------------
if [ -z "$NAME" ]; then
  DEFAULT_NAME="${PRESET}-site"
  echo ""
  read -r -p "Имя выходного бинарного файла [Enter для '${DEFAULT_NAME}']: " INPUT_NAME
  NAME="${INPUT_NAME:-$DEFAULT_NAME}"
fi

# ----------------------------------------------------
# 4. Пароль администратора SiteCraft (/admin)
# ----------------------------------------------------
echo ""
echo -e "${BOLD}Настройка администратора SiteCraft (/admin):${RESET}"
read -r -p "Пароль админа [Enter для '${ADMIN_PASS}', минимум 8 символов]: " INPUT_PASS
ADMIN_PASS="${INPUT_PASS:-$ADMIN_PASS}"

# ----------------------------------------------------
# 5. Сводка конфигурации
# ----------------------------------------------------
echo ""
echo -e "${YELLOW}${BOLD}=== Параметры сборки ===${RESET}"
echo -e "  📦 Пресет ниши:    ${GREEN}$PRESET${RESET}"
echo -e "  🎨 Дизайн-тема:    ${GREEN}$THEME${RESET}"
echo -e "  📁 Имя бинарника:  ${GREEN}bin/$NAME${RESET}"
echo -e "  🔑 Пароль админа:  ${CYAN}(будет сохранён в bcrypt)${RESET}"
echo -e "========================="
echo ""

# Проверка окружения сборки: mise или локальные утилиты
RUN_PREFIX=""
if ! command -v templ &>/dev/null || ! command -v tailwindcss &>/dev/null; then
  if command -v mise &>/dev/null; then
    echo -e "${PURPLE}ℹ️ Утилиты сборки будут запущены через mise exec...${RESET}"
    RUN_PREFIX="mise exec --"
  fi
fi

# ----------------------------------------------------
# 6. Процесс компиляции
# ----------------------------------------------------
echo -e "🔨 ${BOLD}[1/4] Компиляция Templ шаблонов...${RESET}"
if [ -n "$RUN_PREFIX" ]; then
  $RUN_PREFIX templ generate
else
  GOPATH_BIN="$(go env GOPATH 2>/dev/null)/bin"
  export PATH="${GOPATH_BIN}:$PATH"
  templ generate
fi

echo -e "🎨 ${BOLD}[2/4] Минификация Tailwind CSS (styles.css + admin.css)...${RESET}"
if [ -n "$RUN_PREFIX" ]; then
  $RUN_PREFIX tailwindcss -i ui/assets/input.css -o ui/assets/styles.css --minify
  $RUN_PREFIX tailwindcss -i ui/assets/admin_input.css -o ui/assets/admin.css --minify
else
  tailwindcss -i ui/assets/input.css -o ui/assets/styles.css --minify
  tailwindcss -i ui/assets/admin_input.css -o ui/assets/admin.css --minify
fi

echo -e "⚙️  ${BOLD}[3/4] Компиляция единого бинарника Go (Single Binary)...${RESET}"
mkdir -p bin
if [ -n "$RUN_PREFIX" ]; then
  $RUN_PREFIX go build -ldflags="-s -w" -o "bin/$NAME" .
else
  go build -ldflags="-s -w" -o "bin/$NAME" .
fi

echo -e "👤 ${BOLD}[4/4] Инициализация базы данных и пресета...${RESET}"
printf '%s\n' "$ADMIN_PASS" | "./bin/$NAME" init --non-interactive --preset="$PRESET" --theme="$THEME" --port="$PORT" --admin-pass-stdin

echo ""
echo -e "${GREEN}${BOLD}✅ Проект успешно собран и настроен для [${PRESET}] (тема: ${THEME})!${RESET}"
echo -e "Исполняемый файл: ${CYAN}bin/$NAME${RESET}"
echo ""

# ----------------------------------------------------
# 7. Запуск сервера (по запросу)
# ----------------------------------------------------
if [ -z "$AUTORUN" ]; then
  echo -e "Желаете запустить сервер прямо сейчас? (${GREEN}http://127.0.0.1:${PORT}${RESET})"
  read -r -p "[Y/n]: " LAUNCH_CHOICE
  case "$LAUNCH_CHOICE" in
    [nN][oO] | [nN])
      AUTORUN="no"
      ;;
    *)
      AUTORUN="yes"
      ;;
  esac
fi

if [ "$AUTORUN" = "yes" ]; then
  echo ""
  echo -e "🚀 ${BOLD}Запуск сервера SiteCraft...${RESET}"
  echo -e "  🌐 Публичный сайт:   ${CYAN}http://127.0.0.1:${PORT}${RESET}"
  echo -e "  ⚙️  Панель управления: ${CYAN}http://127.0.0.1:${PORT}/admin${RESET}"
  echo -e "     Вход выполняется по заданному паролю администратора."
  echo -e "  (Для остановки нажмите Ctrl+C)"
  echo ""
  exec "./bin/$NAME" serve --http="127.0.0.1:${PORT}" --preset="$PRESET" --theme="$THEME"
else
  echo "Для ручного запуска выполните:"
  echo -e "  ${BOLD}./bin/$NAME serve --http=127.0.0.1:${PORT} --preset=$PRESET --theme=$THEME${RESET}"
  echo ""
  echo "Панель управления SiteCraft: http://127.0.0.1:${PORT}/admin"
fi
