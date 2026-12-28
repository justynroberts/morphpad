// morphpad firmware: draws the layout the host sends, reports touches.
// Protocol is newline delimited JSON at 115200 (see link.go on the host side).
#include <Arduino.h>
#include <ArduinoJson.h>
#include "board.hpp"

#define FW_VERSION "0.1.0"
#define MAX_KEYS 32
#define HOST_TIMEOUT_MS 10000

static LGFX lcd;

struct Key {
  char label[20];
  char sub[20];
  uint8_t tone; // 0 normal, 1 accent, 2 warn, 3 dim
  bool used;
};

struct Palette {
  uint32_t bg, line, text, dim, accent, warn;
};
static const Palette DARK = {0x0B0C0FU, 0x2A2E36U, 0xE6E8ECU, 0x7D838FU, 0xFFB000U, 0xFF5A4FU};
static const Palette LIGHT = {0xF3F1EAU, 0xC9C5BAU, 0x15161AU, 0x6B6F78U, 0xB85C00U, 0xC22B1FU};

static Key keys[MAX_KEYS];
static char layoutName[48];
static int cols = 4, rows = 3, layoutId = 0;
static bool dark = true, hostUp = false;
static uint32_t lastHostMs = 0, lastHelloMs = 0, lastTouchMs = 0;
static int pressed = -1;
static String line;

static const Palette &pal() { return dark ? DARK : LIGHT; }
static bool big() { return lcd.width() >= 400; }
static int headerH() { return big() ? 40 : 26; }
static int cellW() { return lcd.width() / cols; }
static int cellH() { return (lcd.height() - headerH()) / rows; }

static void sendHello() {
  Serial.printf("{\"t\":\"hello\",\"w\":%d,\"h\":%d,\"fw\":\"%s\"}\n", (int)lcd.width(), (int)lcd.height(), FW_VERSION);
  lastHelloMs = millis();
}

static void drawKey(int i, bool down) {
  const Palette &p = pal();
  const Key &k = keys[i];
  int cw = cellW(), ch = cellH();
  int x = (i % cols) * cw, y = headerH() + (i / cols) * ch;
  uint32_t bg = (down && k.used) ? p.text : p.bg;
  lcd.fillRect(x + 1, y + 1, cw - 1, ch - 1, bg);
  if (!k.used) return;

  uint32_t fg = p.text;
  if (k.tone == 1) fg = p.accent;
  if (k.tone == 2) fg = p.warn;
  if (k.tone == 3) fg = p.dim;
  if (down) fg = p.bg;
  if (k.tone == 1 && !down) lcd.fillRect(x + 1, y + 1, 3, ch - 1, p.accent);

  int pad = big() ? 14 : 9;
  lcd.setClipRect(x + 1, y + 1, cw - 2, ch - 2);
  lcd.setTextDatum(lgfx::top_left);
  lcd.setFont(big() ? (const lgfx::IFont *)&fonts::FreeMonoBold12pt7b : (const lgfx::IFont *)&fonts::Font2);
  lcd.setTextColor(fg);
  lcd.drawString(k.label, x + pad, y + pad);
  int labelH = lcd.fontHeight();
  lcd.setFont(big() ? (const lgfx::IFont *)&fonts::FreeMono9pt7b : (const lgfx::IFont *)&fonts::Font0);
  lcd.setTextColor(down ? p.bg : p.dim);
  lcd.drawString(k.sub, x + pad, y + pad + labelH + (big() ? 6 : 4));
  lcd.clearClipRect();
}

static void drawHeader() {
  const Palette &p = pal();
  int h = headerH();
  lcd.fillRect(0, 0, lcd.width(), h, p.bg);
  lcd.setFont(big() ? (const lgfx::IFont *)&fonts::FreeMono9pt7b : (const lgfx::IFont *)&fonts::Font0);
  lcd.setTextDatum(lgfx::middle_left);
  lcd.setTextColor(p.dim);
  String name = layoutName;
  name.toUpperCase();
  lcd.drawString(name, big() ? 14 : 9, h / 2);
  // Link indicator: the only accent in the header.
  int s = big() ? 8 : 6;
  lcd.fillRect(lcd.width() - s - (big() ? 14 : 9), (h - s) / 2, s, s, hostUp ? p.accent : p.line);
  lcd.drawFastHLine(0, h, lcd.width(), p.line);
}

static void drawAll() {
  const Palette &p = pal();
  lcd.startWrite();
  lcd.fillScreen(p.bg);
  drawHeader();
  for (int r = 1; r < rows; r++) lcd.drawFastHLine(0, headerH() + r * cellH(), lcd.width(), p.line);
  for (int c = 1; c < cols; c++) lcd.drawFastVLine(c * cellW(), headerH(), lcd.height() - headerH(), p.line);
  for (int i = 0; i < cols * rows && i < MAX_KEYS; i++) drawKey(i, false);
  lcd.endWrite();
}

static void drawWaiting() {
  const Palette &p = pal();
  lcd.fillScreen(p.bg);
  lcd.setTextDatum(lgfx::top_left);
  lcd.setFont(big() ? (const lgfx::IFont *)&fonts::FreeMonoBold12pt7b : (const lgfx::IFont *)&fonts::Font2);
  lcd.setTextColor(p.text);
  lcd.drawString("morphpad", 14, 14);
  lcd.setFont(big() ? (const lgfx::IFont *)&fonts::FreeMono9pt7b : (const lgfx::IFont *)&fonts::Font0);
  lcd.setTextColor(p.dim);
  lcd.drawString("waiting for host", 14, big() ? 48 : 36);
}

static void handleLine(const String &s) {
  JsonDocument doc;
  if (deserializeJson(doc, s)) return;
  const char *t = doc["t"] | "";
  if (!*t) return;
  lastHostMs = millis();
  bool wasUp = hostUp;
  hostUp = true;

  if (!strcmp(t, "layout")) {
    layoutId = doc["id"] | 0;
    cols = constrain((int)(doc["cols"] | 4), 1, 8);
    rows = constrain((int)(doc["rows"] | 3), 1, 8);
    dark = strcmp(doc["theme"] | "dark", "light") != 0;
    strlcpy(layoutName, doc["name"] | "", sizeof(layoutName));
    JsonArray arr = doc["keys"].as<JsonArray>();
    for (int i = 0; i < MAX_KEYS; i++) {
      Key &k = keys[i];
      k.used = false;
      if (i >= (int)arr.size() || arr[i].isNull()) continue;
      strlcpy(k.label, arr[i]["l"] | "", sizeof(k.label));
      strlcpy(k.sub, arr[i]["s"] | "", sizeof(k.sub));
      k.tone = arr[i]["c"] | 0;
      k.used = k.label[0] != 0;
    }
    pressed = -1;
    drawAll();
  } else if (!wasUp && layoutId) {
    drawHeader();
  }
}

static void pollSerial() {
  while (Serial.available()) {
    char c = (char)Serial.read();
    if (c == '\n') {
      handleLine(line);
      line = "";
    } else if (line.length() < 8000) {
      line += c;
    }
  }
}

static void pollTouch() {
  if (!hostUp || !layoutId) return;
  int32_t tx = 0, ty = 0;
  bool touching = lcd.getTouch(&tx, &ty) > 0;
  uint32_t now = millis();
  if (touching) {
    lastTouchMs = now;
    if (pressed >= 0 || ty < headerH()) return;
    int c = tx / cellW(), r = (ty - headerH()) / cellH();
    if (c < 0 || c >= cols || r < 0 || r >= rows) return;
    int i = r * cols + c;
    if (i >= MAX_KEYS || !keys[i].used) return;
    pressed = i;
    Serial.printf("{\"t\":\"press\",\"i\":%d,\"id\":%d}\n", i, layoutId);
    drawKey(i, true);
  } else if (pressed >= 0 && now - lastTouchMs > 60) {
    // 60ms of no contact before release, resistive panels flicker.
    drawKey(pressed, false);
    pressed = -1;
  }
}

void setup() {
  Serial.setRxBufferSize(8192); // a full layout is one line, the default 256 bytes would truncate it
  Serial.begin(115200);
  lcd.init();
  lcd.setRotation(PAD_ROTATION);
  lcd.setBrightness(200);
  drawWaiting();
  sendHello();
}

void loop() {
  pollSerial();
  pollTouch();
  uint32_t now = millis();
  if (hostUp && now - lastHostMs > HOST_TIMEOUT_MS) {
    hostUp = false;
    layoutId = 0;
    drawWaiting();
  }
  if (!hostUp && now - lastHelloMs > 5000) sendHello();
  delay(5);
}
