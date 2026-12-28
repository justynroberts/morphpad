//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices
#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#include <stdlib.h>
#include <string.h>

static int mp_trusted(int prompt) {
	NSDictionary *opts = @{(__bridge NSString *)kAXTrustedCheckOptionPrompt : @(prompt != 0)};
	return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)opts) ? 1 : 0;
}

// Fallback when Accessibility isn't granted yet: the owner of the frontmost
// normal window. Gives us the app but not the title.
static pid_t mp_front_pid_cg(void) {
	CFArrayRef list = CGWindowListCopyWindowInfo(
		kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
	if (!list) return 0;
	pid_t pid = 0;
	CFIndex n = CFArrayGetCount(list);
	for (CFIndex i = 0; i < n; i++) {
		CFDictionaryRef w = (CFDictionaryRef)CFArrayGetValueAtIndex(list, i);
		int layer = -1, p = 0;
		CFNumberRef l = (CFNumberRef)CFDictionaryGetValue(w, kCGWindowLayer);
		CFNumberRef o = (CFNumberRef)CFDictionaryGetValue(w, kCGWindowOwnerPID);
		if (l) CFNumberGetValue(l, kCFNumberIntType, &layer);
		if (o) CFNumberGetValue(o, kCFNumberIntType, &p);
		if (layer == 0 && p > 0) { pid = p; break; }
	}
	CFRelease(list);
	return pid;
}

// Focused app bundle id and focused window title. Caller frees both strings.
static int mp_front(char **bundle, char **title) {
	@autoreleasepool {
		pid_t pid = 0;
		NSString *t = @"";
		AXUIElementRef app = NULL;
		AXUIElementRef sys = AXUIElementCreateSystemWide();
		CFTypeRef v = NULL;
		if (AXUIElementCopyAttributeValue(sys, kAXFocusedApplicationAttribute, &v) == kAXErrorSuccess && v) {
			app = (AXUIElementRef)v;
			AXUIElementGetPid(app, &pid);
		}
		CFRelease(sys);
		if (pid == 0) pid = mp_front_pid_cg();
		if (pid == 0) {
			if (app) CFRelease(app);
			return 0;
		}
		if (!app) app = AXUIElementCreateApplication(pid);
		// A beachballing app must not stall the poll loop.
		AXUIElementSetMessagingTimeout(app, 0.25);
		CFTypeRef win = NULL;
		if (AXUIElementCopyAttributeValue(app, kAXFocusedWindowAttribute, &win) == kAXErrorSuccess && win) {
			CFTypeRef s = NULL;
			if (AXUIElementCopyAttributeValue((AXUIElementRef)win, kAXTitleAttribute, &s) == kAXErrorSuccess && s) {
				if (CFGetTypeID(s) == CFStringGetTypeID())
					t = [NSString stringWithString:(__bridge NSString *)s];
				CFRelease(s);
			}
			CFRelease(win);
		}
		CFRelease(app);
		NSRunningApplication *ra = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
		NSString *b = ra.bundleIdentifier ?: @"";
		*bundle = strdup(b.UTF8String);
		*title = strdup(t.UTF8String);
		return 1;
	}
}

// Locked, or the display is asleep. Either way nobody is looking at the Mac.
static int mp_away(void) {
	int away = CGDisplayIsAsleep(CGMainDisplayID()) ? 1 : 0;
	CFDictionaryRef d = CGSessionCopyCurrentDictionary();
	if (d) {
		CFTypeRef v = CFDictionaryGetValue(d, CFSTR("CGSSessionScreenIsLocked"));
		if (v && CFGetTypeID(v) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)v)) away = 1;
		CFRelease(d);
	}
	return away;
}

static void mp_post(CGEventRef d, CGEventRef u, CGEventSourceRef src) {
	CGEventPost(kCGHIDEventTap, d);
	CGEventPost(kCGHIDEventTap, u);
	CFRelease(d);
	CFRelease(u);
	if (src) CFRelease(src);
}

static void mp_key(unsigned short code, unsigned long long flags) {
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	CGEventRef d = CGEventCreateKeyboardEvent(src, (CGKeyCode)code, true);
	CGEventRef u = CGEventCreateKeyboardEvent(src, (CGKeyCode)code, false);
	CGEventSetFlags(d, (CGEventFlags)flags);
	CGEventSetFlags(u, (CGEventFlags)flags);
	mp_post(d, u, src);
}

static void mp_unichars(const unsigned short *s, int n) {
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	CGEventRef d = CGEventCreateKeyboardEvent(src, 0, true);
	CGEventRef u = CGEventCreateKeyboardEvent(src, 0, false);
	CGEventKeyboardSetUnicodeString(d, n, s);
	CGEventKeyboardSetUnicodeString(u, n, s);
	CGEventSetFlags(d, 0);
	CGEventSetFlags(u, 0);
	mp_post(d, u, src);
}
*/
import "C"

import (
	"log"
	"time"
	"unicode/utf16"
	"unsafe"
)

func watchFocus(poll time.Duration, out chan<- Focus) {
	if C.mp_trusted(1) == 0 {
		log.Printf("Accessibility permission not granted yet. Until it is, window titles are invisible and keystrokes are dropped.")
		log.Printf("System Settings > Privacy & Security > Accessibility: enable morphpad (or the terminal you launched it from).")
	}
	var last Focus
	for {
		var b, t *C.char
		if C.mp_front(&b, &t) == 1 {
			f := Focus{Bundle: C.GoString(b), Title: C.GoString(t)}
			C.free(unsafe.Pointer(b))
			C.free(unsafe.Pointer(t))
			if f != last {
				last = f
				out <- f
			}
		}
		time.Sleep(poll)
	}
}

func screenAway() bool { return C.mp_away() == 1 }

func postKey(code uint16, flags uint64) {
	C.mp_key(C.ushort(code), C.ulonglong(flags))
}

// typeText sends literal text as unicode key events, so it doesn't depend on
// the keyboard layout. Newline and tab go out as real Return and Tab presses.
func typeText(s string) {
	for _, r := range s {
		switch r {
		case '\n':
			postKey(36, 0)
		case '\t':
			postKey(48, 0)
		default:
			u := utf16.Encode([]rune{r})
			C.mp_unichars((*C.ushort)(unsafe.Pointer(&u[0])), C.int(len(u)))
		}
		time.Sleep(4 * time.Millisecond)
	}
}
