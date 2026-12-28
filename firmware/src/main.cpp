// morphpad firmware: draws the layout the host sends, reports touches.
// Protocol is newline delimited JSON (see link.go on the host side), spoken
// over USB serial at 115200 and, once WiFi is provisioned, over TCP as well.
// The pad answers on whichever link the host last used.
#include <Arduino.h>
#include <ArduinoJson.h>
#include <ESPmDNS.h>
#include <Preferences.h>
#include <WiFi.h>
#include "board.hpp"

#define FW_VERSION "0.2.0"
#define MAX_KEYS 32
#define HOST_TIMEOUT_MS 10000
#define TCP_PORT 7791
#define MDNS_NAME "morphpad" // reachable as morphpad.local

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

static Preferences prefs;
static WiFiServer server(TCP_PORT);
static WiFiClient client;
static Stream *host = &Serial; // the link the host last spoke on
static String serialLine, tcpLine;
static bool wifiWanted = false, wifiUp = false, wifiReported = true;
static uint32_t wifiStartMs = 0;

static const Palette &pal() { return dark ? DARK : LIGHT; }
static bool big() { return lcd.width() >= 400; }
static int headerH() { return big() ? 40 : 26; }
static int cellW() { return lcd.width() / cols; }
static int cellH() { return (lcd.height() - headerH()) / rows; }
static const lgfx::IFont *labelFont() { return big() ? (const lgfx::IFont *)&fonts::FreeMonoBold12pt7b : (const lgfx::IFont *)&fonts::Font2; }
static const lgfx::IFont *smallFont() { return big() ? (const lgfx::IFont *)&fonts::FreeMono9pt7b : (const lgfx::IFont *)&fonts::Font0; }

static void sendHello(Stream &to) {
  to.printf("{\"t\":\"hello\",\"w\":%d,\"h\":%d,\"fw\":\"%s\",\"ip\":\"%s\"}\n", (int)lcd.width(), (int)lcd.height(),
            FW_VERSION, wifiUp ? WiFi.localIP().toString().c_str() : "");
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
  lcd.setFont(labelFont());
  lcd.setTextColor(fg);
  lcd.drawString(k.label, x + pad, y + pad);
  int labelH = lcd.fontHeight();
  lcd.setFont(smallFont());
  lcd.setTextColor(down ? p.bg : p.dim);
  lcd.drawString(k.sub, x + pad, y + pad + labelH + (big() ? 6 : 4));
  lcd.clearClipRect();
}

static void drawHeader() {
  const Palette &p = pal();
  int h = headerH();
  lcd.fillRect(0, 0, lcd.width(), h, p.bg);
  lcd.setFont(smallFont());
  lcd.setTextDatum(lgfx::middle_left);
  lcd.setTextColor(p.dim);
  String name = layoutName;
  name.toUpperCase();
  lcd.drawString(name, big() ? 14 : 9, h / 2);
  // Link indicator, the only accent in the header. Square on USB, outlined on WiFi.
  int s = big() ? 8 : 6;
  int x = lcd.width() - s - (big() ? 14 : 9), y = (h - s) / 2;
  uint32_t c = hostUp ? p.accent : p.line;
  if (host == &Serial)
    lcd.fillRect(x, y, s, s, c);
  else
    lcd.drawRect(x, y, s, s, c);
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
  lcd.setFont(labelFont());
  lcd.setTextColor(p.text);
  lcd.drawString("morphpad", 14, 14);
  lcd.setFont(smallFont());
  lcd.setTextColor(p.dim);
  int y = big() ? 48 : 36, step = big() ? 22 : 14;
  lcd.drawString("waiting for host", 14, y);
  String w = "usb only";
  if (wifiUp)
    w = "wifi " + WiFi.localIP().toString() + "  " MDNS_NAME ".local";
  else if (wifiWanted)
    w = "wifi joining " + prefs.getString("ssid", "");
  lcd.drawString(w, 14, y + step);
}

static void startWifi() {
  String ssid = prefs.getString("ssid", "");
  wifiUp = false;
  client.stop();
  if (!ssid.length()) {
    wifiWanted = false;
    WiFi.disconnect(true);
    WiFi.mode(WIFI_OFF);
    return;
  }
  wifiWanted = true;
  wifiReported = false;
  wifiStartMs = millis();
  WiFi.mode(WIFI_STA);
  WiFi.setHostname(MDNS_NAME);
  WiFi.setAutoReconnect(true);
  WiFi.begin(ssid.c_str(), prefs.getString("pass", "").c_str());
  // Modem sleep parks the radio between beacons and adds 100-300ms stalls.
  // The backlight dwarfs the radio's draw anyway, so keep it awake.
  WiFi.setSleep(false);
}

static void handleLine(const String &s, Stream &from) {
  JsonDocument doc;
  if (deserializeJson(doc, s)) return;
  const char *t = doc["t"] | "";
  if (!*t) return;

  // Credentials are only accepted over the cable, never from the network.
  if (!strcmp(t, "wifi")) {
    if (&from != &Serial) return;
    const char *ssid = doc["ssid"] | "";
    if (*ssid) {
      prefs.putString("ssid", ssid);
      prefs.putString("pass", (const char *)(doc["pass"] | ""));
    } else {
      prefs.remove("ssid");
      prefs.remove("pass");
    }
    startWifi();
    if (!hostUp) drawWaiting();
    return;
  }

  lastHostMs = millis();
  bool changed = !hostUp || host != &from;
  hostUp = true;
  host = &from;

  if (!strcmp(t, "ping")) {
    from.print("{\"t\":\"pong\"}\n");
    if (changed && layoutId) drawHeader();
  } else if (!strcmp(t, "layout")) {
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
  }
}

static void pump(Stream &in, String &buf) {
  while (in.available()) {
    char c = (char)in.read();
    if (c == '\n') {
      handleLine(buf, in);
      buf = "";
    } else if (buf.length() < 8000) {
      buf += c;
    }
  }
}

static void pollWifi() {
  if (!wifiWanted) return;
  bool up = WiFi.status() == WL_CONNECTED;
  if (up && !wifiUp) {
    wifiUp = true;
    server.begin();
    server.setNoDelay(true);
    MDNS.end();
    if (MDNS.begin(MDNS_NAME)) MDNS.addService("morphpad", "tcp", TCP_PORT);
    Serial.printf("{\"t\":\"wifi\",\"state\":\"up\",\"ip\":\"%s\"}\n", WiFi.localIP().toString().c_str());
    wifiReported = true;
    if (!hostUp) drawWaiting();
  } else if (!up && wifiUp) {
    wifiUp = false;
    client.stop();
    if (!hostUp) drawWaiting();
  }
  if (!up && !wifiReported && millis() - wifiStartMs > 15000) {
    Serial.print("{\"t\":\"wifi\",\"state\":\"fail\"}\n");
    wifiReported = true;
  }
  if (!wifiUp) return;

#if ESP_ARDUINO_VERSION_MAJOR >= 3
  WiFiClient c = server.accept();
#else
  WiFiClient c = server.available();
#endif
  if (c) {
    // One host at a time. A new connection replaces the old one, which is
    // what you want when the Mac comes back from sleep with a dead socket.
    client.stop();
    client = c;
    client.setNoDelay(true);
    tcpLine = "";
    sendHello(client);
  }
  if (client.connected()) pump(client, tcpLine);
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
    host->printf("{\"t\":\"press\",\"i\":%d,\"id\":%d}\n", i, layoutId);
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
  prefs.begin("morphpad", false);
  lcd.init();
  lcd.setRotation(PAD_ROTATION);
  lcd.setBrightness(200);
  startWifi();
  drawWaiting();
  sendHello(Serial);
  lastHelloMs = millis();
}

void loop() {
  pump(Serial, serialLine);
  pollWifi();
  pollTouch();
  uint32_t now = millis();
  if (hostUp && now - lastHostMs > HOST_TIMEOUT_MS) {
    hostUp = false;
    layoutId = 0;
    host = &Serial;
    drawWaiting();
  }
  if (!hostUp && now - lastHelloMs > 5000) {
    sendHello(Serial);
    if (wifiUp && client.connected()) sendHello(client);
    lastHelloMs = now;
  }
  delay(2);
}
