// Display and touch wiring per board. Adding another CYD variant means adding
// one more block here and an env in platformio.ini; main.cpp is resolution agnostic.
#pragma once
#define LGFX_USE_V1
#include <LovyanGFX.hpp>

#if defined(BOARD_CYD2432S028)

#define PAD_ROTATION 1 // landscape, USB on the right

class LGFX : public lgfx::LGFX_Device {
  lgfx::Panel_ILI9341 _panel; // the two-USB-port revision uses ST7789: swap to lgfx::Panel_ST7789
  lgfx::Bus_SPI _bus;
  lgfx::Light_PWM _light;
  lgfx::Touch_XPT2046 _touch;

public:
  LGFX() {
    {
      auto c = _bus.config();
      c.spi_host = HSPI_HOST;
      c.spi_mode = 0;
      c.freq_write = 40000000;
      c.freq_read = 16000000;
      c.pin_sclk = 14;
      c.pin_mosi = 13;
      c.pin_miso = 12;
      c.pin_dc = 2;
      _bus.config(c);
      _panel.setBus(&_bus);
    }
    {
      auto c = _panel.config();
      c.pin_cs = 15;
      c.pin_rst = -1;
      c.pin_busy = -1;
      c.panel_width = 240;
      c.panel_height = 320;
      c.readable = true;
      c.invert = false;
      c.rgb_order = false;
      c.bus_shared = false;
      _panel.config(c);
    }
    {
      auto c = _light.config();
      c.pin_bl = 21;
      c.freq = 12000;
      c.pwm_channel = 7;
      _light.config(c);
      _panel.setLight(&_light);
    }
    {
      // Touch sits on its own SPI bus on this board.
      auto c = _touch.config();
      c.spi_host = VSPI_HOST;
      c.freq = 1000000;
      c.pin_sclk = 25;
      c.pin_mosi = 32;
      c.pin_miso = 39;
      c.pin_cs = 33;
      c.pin_int = -1;
      c.bus_shared = false;
      // Raw ADC range. If presses land on the wrong key, tune these four
      // numbers or change offset_rotation (0..7).
      c.x_min = 300;
      c.x_max = 3900;
      c.y_min = 200;
      c.y_max = 3700;
      c.offset_rotation = 0;
      _touch.config(c);
      _panel.setTouch(&_touch);
    }
    setPanel(&_panel);
  }
};

#elif defined(BOARD_GUITION4848S040)

#include <lgfx/v1/platforms/esp32s3/Bus_RGB.hpp>
#include <lgfx/v1/platforms/esp32s3/Panel_RGB.hpp>

#define PAD_ROTATION 0

class LGFX : public lgfx::LGFX_Device {
  lgfx::Panel_ST7701_guition_esp32_4848S040 _panel;
  lgfx::Bus_RGB _bus;
  lgfx::Light_PWM _light;
  lgfx::Touch_GT911 _touch;

public:
  LGFX() {
    {
      auto c = _panel.config();
      c.memory_width = 480;
      c.memory_height = 480;
      c.panel_width = 480;
      c.panel_height = 480;
      _panel.config(c);
    }
    {
      auto c = _panel.config_detail();
      c.pin_cs = 39;
      c.pin_sclk = 48;
      c.pin_mosi = 47;
      c.use_psram = 1;
      _panel.config_detail(c);
    }
    {
      auto c = _bus.config();
      c.panel = &_panel;
      c.pin_d0 = 4;   // B0
      c.pin_d1 = 5;
      c.pin_d2 = 6;
      c.pin_d3 = 7;
      c.pin_d4 = 15;  // B4
      c.pin_d5 = 8;   // G0
      c.pin_d6 = 20;
      c.pin_d7 = 3;
      c.pin_d8 = 46;
      c.pin_d9 = 9;
      c.pin_d10 = 10; // G5
      c.pin_d11 = 11; // R0
      c.pin_d12 = 12;
      c.pin_d13 = 13;
      c.pin_d14 = 14;
      c.pin_d15 = 0;  // R4
      c.pin_henable = 18;
      c.pin_vsync = 17;
      c.pin_hsync = 16;
      c.pin_pclk = 21;
      c.freq_write = 14000000;
      c.hsync_polarity = 1;
      c.hsync_front_porch = 10;
      c.hsync_pulse_width = 8;
      c.hsync_back_porch = 50;
      c.vsync_polarity = 1;
      c.vsync_front_porch = 10;
      c.vsync_pulse_width = 8;
      c.vsync_back_porch = 20;
      c.pclk_idle_high = 0;
      c.de_idle_high = 1;
      _bus.config(c);
      _panel.setBus(&_bus);
    }
    {
      auto c = _light.config();
      c.pin_bl = 38;
      c.freq = 12000;
      c.pwm_channel = 7;
      _light.config(c);
      _panel.setLight(&_light);
    }
    {
      auto c = _touch.config();
      c.i2c_port = I2C_NUM_1;
      c.pin_sda = 19;
      c.pin_scl = 45;
      c.pin_int = -1;
      c.pin_rst = -1;
      c.freq = 400000;
      c.x_min = 0;
      c.x_max = 479;
      c.y_min = 0;
      c.y_max = 479;
      c.bus_shared = false;
      c.offset_rotation = 0;
      _touch.config(c);
      _panel.setTouch(&_touch);
    }
    setPanel(&_panel);
  }
};

#else
#error "Pick a board: -DBOARD_CYD2432S028 or -DBOARD_GUITION4848S040"
#endif
