// morphpad firmware: draws the layout the host sends, reports touches.
// Protocol is newline delimited JSON (see link.go on the host side), spoken
// over USB serial at 230400 and, once WiFi is provisioned, over TCP as well.
// The pad answers on whichever link the host last used.
//
// Screen: header strip, a page of big icon tiles (2x2 by default), and a nav
// strip with back / menu / forward. Paging is local, so it's instant.
#include <Arduino.h>
#include <ArduinoJson.h>
#include <ESPmDNS.h>
#include <Preferences.h>
#include <WiFi.h>
#include <mbedtls/base64.h>
#include <mbedtls/md.h>
#include "board.hpp"

#define FW_VERSION "0.8.0"
#define MAX_KEYS 32
#define MAX_ICONS 64
#define HOST_TIMEOUT_MS 10000
#define TCP_PORT 7791
#define MDNS_NAME "morphpad" // reachable as morphpad.local
#define BAUD 230400

static LGFX lcd;

struct Key {
  char label[20];
  char sub[20];
  char icon[24];
  uint8_t tone; // 0 normal, 1 accent, 2 warn, 3 dim
  bool used, hasBg, hold; // hold: has a long-press action, so a tap is sent on release
  uint32_t bg;
};

struct Icon {
  char name[24];
  uint8_t *data; // 1-bit mask, rows byte padded, MSB first
  uint16_t w, h;
};

struct Palette {
  uint32_t bg, line, text, dim, tile, tileDim, accent, onAccent, warn, onWarn;
};
static const Palette DARK = {0x0B0C0FU, 0x2A2E36U, 0xE6E8ECU, 0x7D838FU, 0x1E222AU,
                             0x14171CU, 0xFFB000U, 0x0B0C0FU, 0xD63B2FU, 0xFFFFFFU};
static const Palette LIGHT = {0xF3F1EAU, 0xC9C5BAU, 0x15161AU, 0x6B6F78U, 0xDFDBD0U,
                              0xE9E6DDU, 0xB85C00U, 0xFFFFFFU, 0xC22B1FU, 0xFFFFFFU};

static Key keys[MAX_KEYS];
static Icon icons[MAX_ICONS];
static int nIcons = 0, nKeys = 0;
static char layoutName[48];
static int cols = 2, rows = 2, layoutId = 0, page = 0;
static bool dark = true, hostUp = false, pinned = false, menuOpen = false;
static uint32_t lastHostMs = 0, lastHelloMs = 0, lastTouchMs = 0;
static int pressedKey = 0;      // absolute index of the tile under the finger
static bool holdSent = false;
static uint32_t pressStartMs = 0;
#define HOLD_MS 550
static int pressed = -1; // -1 none, >=0 tile slot on this page, -2 nav, -3 the touch that woke the screen
static int dimAfterS = 0;
static bool dimmed = false;
static uint32_t lastActiveMs = 0;
#define DIM 24
static int bright = 200;       // set by the host with each layout
static bool swipeOn = false;   // swipe to page; keys then fire on release
static bool blanked = false;   // Mac locked or asleep: screen off, touches ignored
static String token;           // pairing token, set over USB; empty means unpaired
static bool tcpAuthed = false; // the TCP host has proved it holds the token
static char nonce[33];

static Preferences prefs;
static WiFiServer server(TCP_PORT);
static WiFiClient client;
static Stream *host = &Serial; // the link the host last spoke on
static String serialLine, tcpLine;
static bool wifiWanted = false, wifiUp = false, wifiReported = true;
static uint32_t wifiStartMs = 0;

// ---- geometry -------------------------------------------------------------

static const Palette &pal() { return dark ? DARK : LIGHT; }
static bool big() { return lcd.width() >= 400; }
static int headerH() { return big() ? 36 : 22; }
static int navH() { return big() ? 76 : 46; }
static int gap() { return big() ? 8 : 4; }
static int iconSize() { return big() ? 96 : 40; }
static int perPage() { return cols * rows; }
static int pages() { return max(1, (nKeys + perPage() - 1) / perPage()); }
static int cellW() { return lcd.width() / cols; }
static int cellH() { return (lcd.height() - headerH() - navH()) / rows; }
static const lgfx::IFont *labelFont() { return big() ? (const lgfx::IFont *)&fonts::FreeSansBold18pt7b : (const lgfx::IFont *)&fonts::FreeSansBold9pt7b; }
static const lgfx::IFont *smallFont() { return big() ? (const lgfx::IFont *)&fonts::FreeSans9pt7b : (const lgfx::IFont *)&fonts::Font0; }

// HMAC-SHA256 as hex. Each side signs the other's nonce with the pairing
// token, so the token itself never crosses the network.
static String hmacHex(const String &key, const String &msg) {
  uint8_t out[32];
  mbedtls_md_hmac(mbedtls_md_info_from_type(MBEDTLS_MD_SHA256), (const uint8_t *)key.c_str(), key.length(),
                  (const uint8_t *)msg.c_str(), msg.length(), out);
  char hex[65];
  for (int i = 0; i < 32; i++) sprintf(hex + i * 2, "%02x", out[i]);
  return String(hex);
}

static void sendHello(Stream &to) {
  bool net = &to != &Serial;
  to.printf("{\"t\":\"hello\",\"w\":%d,\"h\":%d,\"fw\":\"%s\",\"ic\":%d,\"ip\":\"%s\",\"auth\":%s,\"n\":\"%s\"}\n",
            (int)lcd.width(), (int)lcd.height(), FW_VERSION, iconSize(),
            wifiUp ? WiFi.localIP().toString().c_str() : "", (net && token.length()) ? "true" : "false", net ? nonce : "");
}

// ---- icons ----------------------------------------------------------------

static Icon *findIcon(const char *name) {
  if (!*name) return nullptr;
  for (int i = 0; i < nIcons; i++)
    if (!strcmp(icons[i].name, name)) return &icons[i];
  return nullptr;
}

static void clearIcons() {
  for (int i = 0; i < nIcons; i++) free(icons[i].data);
  nIcons = 0;
}

static void storeIcon(const char *name, int w, int h, const char *b64) {
  if (!*name || w < 1 || h < 1 || w > 128 || h > 128) return;
  size_t need = (size_t)((w + 7) / 8) * h, got = 0;
  uint8_t *buf = (uint8_t *)malloc(need);
  if (!buf) return;
  if (mbedtls_base64_decode(buf, need, &got, (const unsigned char *)b64, strlen(b64)) != 0 || got != need) {
    free(buf);
    return;
  }
  Icon *ic = findIcon(name);
  if (ic) {
    free(ic->data);
  } else if (nIcons < MAX_ICONS) {
    ic = &icons[nIcons++];
    strlcpy(ic->name, name, sizeof(ic->name));
  } else {
    free(buf); // the host sends iconclear before this can happen
    return;
  }
  ic->data = buf;
  ic->w = w;
  ic->h = h;
}

// ---- drawing --------------------------------------------------------------

static void tileColours(const Key &k, uint32_t &fill, uint32_t &ink) {
  const Palette &p = pal();
  if (k.hasBg) {
    fill = k.bg;
    uint32_t lum = (((fill >> 16) & 0xFF) * 299 + ((fill >> 8) & 0xFF) * 587 + (fill & 0xFF) * 114) / 1000;
    ink = lum > 150 ? 0x0B0C0FU : 0xFFFFFFU;
    return;
  }
  switch (k.tone) {
  case 1: fill = p.accent; ink = p.onAccent; break;
  case 2: fill = p.warn; ink = p.onWarn; break;
  case 3: fill = p.tileDim; ink = p.dim; break;
  default: fill = p.tile; ink = p.text; break;
  }
}

static void drawKey(int slot, bool down) {
  const Palette &p = pal();
  int g = gap();
  int x = (slot % cols) * cellW() + g / 2, y = headerH() + (slot / cols) * cellH() + g / 2;
  int w = cellW() - g, h = cellH() - g;
  int i = page * perPage() + slot;
  if (i >= nKeys || !keys[i].used) {
    lcd.fillRect(x, y, w, h, p.bg);
    return;
  }
  const Key &k = keys[i];
  uint32_t fill, ink;
  tileColours(k, fill, ink);
  if (down) {
    // Pressed: the tile flips to its ink colour.
    uint32_t t = fill;
    fill = ink;
    ink = t;
  }
  lcd.fillRoundRect(x, y, w, h, 4, fill);

  int pad = big() ? 16 : 8;
  int textLeft = x + pad;
  lcd.setClipRect(x, y, w, h);
  Icon *ic = findIcon(k.icon);
  if (ic) {
    lcd.drawBitmap(x + pad, y + pad, ic->data, ic->w, ic->h, ink);
    textLeft = x + pad + ic->w + pad;
  }
  lcd.setFont(labelFont());
  // Live labels (track titles, branch names) can run long: step down a size before clipping.
  if (lcd.textWidth(k.label) > w - 2 * pad)
    lcd.setFont(big() ? (const lgfx::IFont *)&fonts::FreeSansBold12pt7b : (const lgfx::IFont *)&fonts::Font2);
  lcd.setTextColor(ink);
  lcd.setTextDatum(lgfx::bottom_left);
  lcd.drawString(k.label, x + pad, y + h - pad + (big() ? 6 : 3));
  // Hint sits top right, clipped so it can never run into the icon.
  lcd.setClipRect(textLeft, y, x + w - textLeft, h);
  lcd.setFont(smallFont());
  lcd.setTextDatum(lgfx::top_right);
  lcd.drawString(k.sub, x + w - pad, y + pad);
  lcd.clearClipRect();
  // Corner notch: this key does something else on a long press.
  if (k.hold) {
    int n = big() ? 16 : 9;
    lcd.fillTriangle(x + w - 1, y + h - 1 - n, x + w - 1, y + h - 1, x + w - 1 - n, y + h - 1, ink);
  }
}

static void drawHeader() {
  const Palette &p = pal();
  int h = headerH(), m = big() ? 14 : 8;
  lcd.fillRect(0, 0, lcd.width(), h, p.bg);
  lcd.setFont(smallFont());
  lcd.setTextDatum(lgfx::middle_left);
  lcd.setTextColor(p.dim);
  String name = layoutName;
  name.toUpperCase();
  int nx = m;
  if (pinned) {
    lcd.setTextColor(p.accent);
    lcd.drawString("PIN", nx, h / 2);
    nx += lcd.textWidth("PIN ") + 2;
    lcd.setTextColor(p.dim);
  }
  lcd.drawString(name, nx, h / 2);

  // Right side: link square (filled on USB, outlined on WiFi), then page n/m.
  int s = big() ? 10 : 6;
  int x = lcd.width() - s - m, y = (h - s) / 2;
  uint32_t c = hostUp ? p.accent : p.line;
  if (host == &Serial)
    lcd.fillRect(x, y, s, s, c);
  else
    lcd.drawRect(x, y, s, s, c);
  if (pages() > 1) {
    char buf[12];
    snprintf(buf, sizeof(buf), "%d/%d", page + 1, pages());
    lcd.setTextDatum(lgfx::middle_right);
    lcd.drawString(buf, x - m, h / 2);
  }
}

// Nav strip: back, menu, forward. Three tiles, same language as the keys.
static void drawNav(int downBtn) {
  const Palette &p = pal();
  int g = gap(), top = lcd.height() - navH(), bw = lcd.width() / 3;
  bool multi = pages() > 1;
  for (int b = 0; b < 3; b++) {
    int x = b * bw + g / 2, y = top + g / 2, w = bw - g, h = navH() - g;
    bool active = (b == 1) || multi;
    uint32_t fill = (b == 1 && menuOpen) ? p.accent : p.tile;
    uint32_t ink = (b == 1 && menuOpen) ? p.onAccent : (active ? p.text : p.line);
    if (downBtn == b && active) {
      uint32_t t = fill;
      fill = ink;
      ink = t;
    }
    lcd.fillRoundRect(x, y, w, h, 4, fill);
    int cx = x + w / 2, cy = y + h / 2, r = h / 4;
    if (b == 0) {
      lcd.fillTriangle(cx - r, cy, cx + r * 2 / 3, cy - r, cx + r * 2 / 3, cy + r, ink);
    } else if (b == 2) {
      lcd.fillTriangle(cx + r, cy, cx - r * 2 / 3, cy - r, cx - r * 2 / 3, cy + r, ink);
    } else {
      // 2x2 grid glyph: "all layouts".
      int q = r * 3 / 4, sp = max(2, r / 4);
      lcd.fillRect(cx - q - sp, cy - q - sp, q, q, ink);
      lcd.fillRect(cx + sp, cy - q - sp, q, q, ink);
      lcd.fillRect(cx - q - sp, cy + sp, q, q, ink);
      lcd.fillRect(cx + sp, cy + sp, q, q, ink);
    }
  }
}

static void drawPage() {
  lcd.startWrite();
  drawHeader();
  for (int s = 0; s < perPage(); s++) drawKey(s, false);
  lcd.endWrite();
}

static void drawAll() {
  lcd.startWrite();
  lcd.fillScreen(pal().bg);
  drawPage();
  drawNav(-1);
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
  int y = big() ? 64 : 44, step = big() ? 24 : 14;
  lcd.drawString("waiting for host", 14, y);
  String w = "usb only";
  if (wifiUp)
    w = "wifi " + WiFi.localIP().toString() + "  " MDNS_NAME ".local";
  else if (wifiWanted)
    w = "wifi joining " + prefs.getString("ssid", "");
  lcd.drawString(w, 14, y + step);
}

// ---- links ----------------------------------------------------------------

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

static void fillKey(Key &k, JsonVariantConst v) {
  strlcpy(k.label, v["l"] | "", sizeof(k.label));
  strlcpy(k.sub, v["s"] | "", sizeof(k.sub));
  strlcpy(k.icon, v["ic"] | "", sizeof(k.icon));
  k.tone = v["c"] | 0;
  k.hasBg = !v["bg"].isNull();
  k.bg = v["bg"] | 0;
  k.hold = v["h"] | false;
  k.used = k.label[0] != 0;
}

static void handleLine(const String &s, Stream &from) {
  JsonDocument doc;
  if (deserializeJson(doc, s)) return;
  const char *t = doc["t"] | "";
  if (!*t) return;

  // A paired pad takes nothing from the network until the host has proved it
  // holds the token. The one message it will read is that proof.
  if (&from != &Serial && token.length() && !tcpAuthed) {
    if (strcmp(t, "auth")) return;
    String mac = doc["mac"] | "";
    if (mac.length() != 64 || mac != hmacHex(token, nonce)) {
      client.stop();
      return;
    }
    tcpAuthed = true;
    from.printf("{\"t\":\"authok\",\"mac\":\"%s\"}\n", hmacHex(token, String((const char *)(doc["n"] | ""))).c_str());
    return;
  }

  // Credentials are only accepted over the cable, never from the network.
  if (!strcmp(t, "wifi")) {
    if (&from != &Serial) return;
    const char *ssid = doc["ssid"] | "";
    if (*ssid) {
      prefs.putString("ssid", ssid);
      prefs.putString("pass", (const char *)(doc["pass"] | ""));
      prefs.putString("token", (const char *)(doc["token"] | ""));
    } else {
      prefs.remove("ssid");
      prefs.remove("pass");
      prefs.remove("token");
    }
    token = prefs.getString("token", "");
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
  } else if (!strcmp(t, "blank")) {
    blanked = doc["on"] | false;
    dimmed = false;
    lastActiveMs = millis();
    lcd.setBrightness(blanked ? 0 : bright);
  } else if (!strcmp(t, "icon")) {
    storeIcon(doc["n"] | "", doc["w"] | 0, doc["h"] | 0, doc["d"] | "");
  } else if (!strcmp(t, "iconclear")) {
    clearIcons();
  } else if (!strcmp(t, "key")) {
    // A live tile changed. Redraw it alone, and only if its page is showing.
    int i = doc["i"] | -1;
    if ((int)(doc["id"] | -1) != layoutId || i < 0 || i >= nKeys) return;
    fillKey(keys[i], doc.as<JsonVariantConst>());
    int slot = i - page * perPage();
    if (slot >= 0 && slot < perPage()) drawKey(slot, pressed == slot);
  } else if (!strcmp(t, "layout")) {
    layoutId = doc["id"] | 0;
    cols = constrain((int)(doc["cols"] | 2), 1, 4);
    rows = constrain((int)(doc["rows"] | 2), 1, 4);
    dark = strcmp(doc["theme"] | "dark", "light") != 0;
    pinned = doc["pin"] | false;
    menuOpen = doc["menu"] | false;
    dimAfterS = doc["dim"] | 0;
    swipeOn = doc["sw"] | false;
    int br = constrain((int)(doc["br"] | 200), 10, 255);
    if (br != bright) {
      bright = br;
      if (!blanked && !dimmed) lcd.setBrightness(bright);
    }
    strlcpy(layoutName, doc["name"] | "", sizeof(layoutName));
    JsonArray arr = doc["keys"].as<JsonArray>();
    nKeys = min((int)arr.size(), MAX_KEYS);
    for (int i = 0; i < MAX_KEYS; i++) {
      Key &k = keys[i];
      k.used = false;
      if (i >= nKeys || arr[i].isNull()) continue;
      fillKey(k, arr[i]);
    }
    page = 0;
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
    tcpAuthed = false;
    for (int i = 0; i < 4; i++) sprintf(nonce + i * 8, "%08x", (unsigned)esp_random());
    sendHello(client);
  }
  if (client.connected()) pump(client, tcpLine);
}

// ---- touch ----------------------------------------------------------------

static int navBtn = -1;
static int32_t startX = 0, lastX = 0;

static void turnPage(int dir) {
  if (pages() < 2) return;
  page = (page + (dir < 0 ? pages() - 1 : 1)) % pages();
  drawPage();
}

// pressed: -1 nothing, >=0 a tile slot on this page, -2 a nav button,
// -3 the touch that woke a dimmed screen, -4 a touch on an empty tile (only
// tracked so a swipe can start there).
static void pollTouch() {
  if (!hostUp || !layoutId || blanked) return;
  int32_t tx = 0, ty = 0;
  bool touching = lcd.getTouch(&tx, &ty) > 0;
  uint32_t now = millis();
  if (touching) {
    lastTouchMs = lastActiveMs = now;
    lastX = tx;
    if (dimmed) {
      // The first touch on a dimmed screen only wakes it.
      dimmed = false;
      lcd.setBrightness(bright);
      pressed = -3;
      return;
    }
    bool moved = abs(lastX - startX) > lcd.width() / 10;
    if (pressed >= 0 && keys[pressedKey].hold && !holdSent && !moved && now - pressStartMs > HOLD_MS) {
      holdSent = true;
      host->printf("{\"t\":\"press\",\"i\":%d,\"id\":%d,\"hold\":true}\n", pressedKey, layoutId);
      drawKey(pressed, false); // the tile pops back up the moment the hold registers
    }
    if (pressed != -1 || ty < headerH()) return;
    startX = tx;
    if (ty >= lcd.height() - navH()) {
      navBtn = constrain((int)(tx / (lcd.width() / 3)), 0, 2);
      pressed = -2;
      drawNav(navBtn);
      if (navBtn == 1)
        host->printf("{\"t\":\"menu\",\"id\":%d}\n", layoutId);
      else
        turnPage(navBtn == 0 ? -1 : 1);
      return;
    }
    int c = tx / cellW(), r = (ty - headerH()) / cellH();
    if (c < 0 || c >= cols || r < 0 || r >= rows) return;
    int slot = r * cols + c, i = page * perPage() + slot;
    if (i >= nKeys || !keys[i].used) {
      if (swipeOn) pressed = -4;
      return;
    }
    pressed = slot;
    pressedKey = i;
    pressStartMs = now;
    holdSent = false;
    // A key fires on touch-down, so it feels instant, unless it has to wait to
    // see what the finger does next: it has a hold action, or swiping is on.
    if (!keys[i].hold && !swipeOn) host->printf("{\"t\":\"press\",\"i\":%d,\"id\":%d}\n", i, layoutId);
    drawKey(slot, true);
  } else if (pressed != -1 && now - lastTouchMs > 60) {
    // 60ms of no contact before release, resistive panels flicker.
    int was = pressed;
    pressed = -1;
    bool swiped = swipeOn && (was >= 0 || was == -4) && abs(lastX - startX) > lcd.width() / 4;
    if (was == -2) {
      drawNav(-1);
    } else if (swiped) {
      turnPage(lastX < startX ? 1 : -1); // drag left for the next page
    } else if (was >= 0) {
      if ((keys[pressedKey].hold || swipeOn) && !holdSent)
        host->printf("{\"t\":\"press\",\"i\":%d,\"id\":%d}\n", pressedKey, layoutId);
      drawKey(was, false);
    }
  }
}

void setup() {
  Serial.setRxBufferSize(16384); // layouts and icons arrive as long single lines
  Serial.begin(BAUD);
  prefs.begin("morphpad", false);
  token = prefs.getString("token", "");
  nonce[0] = 0;
  lcd.init();
  lcd.setRotation(PAD_ROTATION);
  lcd.setBrightness(bright);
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
  if (dimAfterS > 0 && !dimmed && !blanked && now - lastActiveMs > (uint32_t)dimAfterS * 1000) {
    dimmed = true;
    lcd.setBrightness(DIM);
  }
  if (!hostUp && now - lastHelloMs > 5000) {
    sendHello(Serial);
    if (wifiUp && client.connected()) sendHello(client);
    lastHelloMs = now;
  }
  delay(2);
}
