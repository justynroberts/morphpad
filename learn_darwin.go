//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices
#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

// ---- front app ------------------------------------------------------------

static int mpl_front(int *pid, char **bundle, char **name) {
	@autoreleasepool {
		pid_t p = 0;
		AXUIElementRef sys = AXUIElementCreateSystemWide();
		CFTypeRef v = NULL;
		if (AXUIElementCopyAttributeValue(sys, kAXFocusedApplicationAttribute, &v) == kAXErrorSuccess && v) {
			AXUIElementGetPid((AXUIElementRef)v, &p);
			CFRelease(v);
		}
		CFRelease(sys);
		if (p == 0) return 0;
		NSRunningApplication *ra = [NSRunningApplication runningApplicationWithProcessIdentifier:p];
		if (!ra) return 0;
		*pid = (int)p;
		*bundle = strdup((ra.bundleIdentifier ?: @"").UTF8String);
		*name = strdup((ra.localizedName ?: @"App").UTF8String);
		return 1;
	}
}

// ---- menu bar dump ----------------------------------------------------------
// One line per menu item that has a shortcut: path \t char \t virtual key \t modifiers

static NSString *mpl_str(AXUIElementRef el, CFStringRef attr) {
	CFTypeRef v = NULL;
	NSString *s = @"";
	if (AXUIElementCopyAttributeValue(el, attr, &v) == kAXErrorSuccess && v) {
		if (CFGetTypeID(v) == CFStringGetTypeID()) s = [NSString stringWithString:(__bridge NSString *)v];
		CFRelease(v);
	}
	return s;
}

static int mpl_int(AXUIElementRef el, CFStringRef attr, int fallback) {
	CFTypeRef v = NULL;
	int n = fallback;
	if (AXUIElementCopyAttributeValue(el, attr, &v) == kAXErrorSuccess && v) {
		if (CFGetTypeID(v) == CFNumberGetTypeID()) CFNumberGetValue((CFNumberRef)v, kCFNumberIntType, &n);
		CFRelease(v);
	}
	return n;
}

static void mpl_walk(AXUIElementRef el, NSString *path, NSMutableString *out, int depth) {
	if (depth > 6) return;
	CFTypeRef kids = NULL;
	if (AXUIElementCopyAttributeValue(el, kAXChildrenAttribute, &kids) != kAXErrorSuccess || !kids) return;
	if (CFGetTypeID(kids) != CFArrayGetTypeID()) { CFRelease(kids); return; }
	NSArray *arr = (__bridge_transfer NSArray *)kids;
	for (id k in arr) {
		AXUIElementRef c = (__bridge AXUIElementRef)k;
		NSString *title = [mpl_str(c, kAXTitleAttribute) stringByReplacingOccurrencesOfString:@"\t" withString:@" "];
		NSString *p = path;
		if (title.length) p = path.length ? [NSString stringWithFormat:@"%@ > %@", path, title] : title;
		NSString *ch = mpl_str(c, kAXMenuItemCmdCharAttribute);
		int vk = mpl_int(c, kAXMenuItemCmdVirtualKeyAttribute, -1);
		int mods = mpl_int(c, kAXMenuItemCmdModifiersAttribute, 0);
		if (title.length && (ch.length || vk >= 0)) [out appendFormat:@"%@\t%@\t%d\t%d\n", p, ch, vk, mods];
		mpl_walk(c, p, out, depth + 1);
	}
}

static char *mpl_menus(int pid) {
	@autoreleasepool {
		NSMutableString *out = [NSMutableString string];
		AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
		AXUIElementSetMessagingTimeout(app, 1.0);
		CFTypeRef bar = NULL;
		if (AXUIElementCopyAttributeValue(app, kAXMenuBarAttribute, &bar) == kAXErrorSuccess && bar) {
			mpl_walk((AXUIElementRef)bar, @"", out, 0);
			CFRelease(bar);
		}
		CFRelease(app);
		return strdup(out.UTF8String);
	}
}

// ---- keyboard watcher -------------------------------------------------------
// A listen-only event tap on its own thread. Presses go into a small ring
// that Go drains by polling, which keeps callbacks out of cgo entirely.

#define MPL_Q 64
static CFMachPortRef mpl_tap;
static struct { unsigned short code; unsigned long long flags; } mpl_q[MPL_Q];
static int mpl_head, mpl_tail;
static pthread_mutex_t mpl_mu = PTHREAD_MUTEX_INITIALIZER;

static CGEventRef mpl_cb(CGEventTapProxy proxy, CGEventType type, CGEventRef e, void *ref) {
	if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
		CGEventTapEnable(mpl_tap, true);
		return e;
	}
	if (type == kCGEventKeyDown && !CGEventGetIntegerValueField(e, kCGKeyboardEventAutorepeat)) {
		pthread_mutex_lock(&mpl_mu);
		int next = (mpl_head + 1) % MPL_Q;
		if (next != mpl_tail) {
			mpl_q[mpl_head].code = (unsigned short)CGEventGetIntegerValueField(e, kCGKeyboardEventKeycode);
			mpl_q[mpl_head].flags = (unsigned long long)CGEventGetFlags(e);
			mpl_head = next;
		}
		pthread_mutex_unlock(&mpl_mu);
	}
	return e;
}

static void *mpl_thread(void *arg) {
	CFRunLoopSourceRef src = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, mpl_tap, 0);
	CFRunLoopAddSource(CFRunLoopGetCurrent(), src, kCFRunLoopCommonModes);
	CGEventTapEnable(mpl_tap, true);
	CFRunLoopRun();
	return NULL;
}

static int mpl_start(void) {
	mpl_tap = CGEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap, kCGEventTapOptionListenOnly,
	                           CGEventMaskBit(kCGEventKeyDown), mpl_cb, NULL);
	if (!mpl_tap) return 0;
	pthread_t t;
	return pthread_create(&t, NULL, mpl_thread, NULL) == 0;
}

static int mpl_next(unsigned short *code, unsigned long long *flags) {
	int ok = 0;
	pthread_mutex_lock(&mpl_mu);
	if (mpl_tail != mpl_head) {
		*code = mpl_q[mpl_tail].code;
		*flags = mpl_q[mpl_tail].flags;
		mpl_tail = (mpl_tail + 1) % MPL_Q;
		ok = 1;
	}
	pthread_mutex_unlock(&mpl_mu);
	return ok;
}
*/
import "C"

import "unsafe"

func frontApp() (pid int, bundle, name string, ok bool) {
	var p C.int
	var b, n *C.char
	if C.mpl_front(&p, &b, &n) != 1 {
		return 0, "", "", false
	}
	defer C.free(unsafe.Pointer(b))
	defer C.free(unsafe.Pointer(n))
	return int(p), C.GoString(b), C.GoString(n), true
}

func appMenus(pid int) string {
	s := C.mpl_menus(C.int(pid))
	defer C.free(unsafe.Pointer(s))
	return C.GoString(s)
}

func learnStart() bool { return C.mpl_start() == 1 }

func learnNext() (uint16, uint64, bool) {
	var code C.ushort
	var flags C.ulonglong
	if C.mpl_next(&code, &flags) != 1 {
		return 0, 0, false
	}
	return uint16(code), uint64(flags), true
}
