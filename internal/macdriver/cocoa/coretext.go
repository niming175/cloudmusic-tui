//go:build darwin

package cocoa

import (
	"math"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/go-musicfox/go-musicfox/internal/macdriver"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
)

var (
	ctOnce sync.Once
	ctOK   bool

	class_NSAttributedString   objc.Class
	sel_initWithStringAttrs    = objc.RegisterName("initWithString:attributes:")
	cfRelease                  func(cf uintptr)
	cgColorSpaceCreateDevGray  func() uintptr
	cgColorSpaceRelease        func(space uintptr)
	cgBitmapContextCreate      func(data unsafe.Pointer, width, height, bitsPerComponent, bytesPerRow, space uintptr, bitmapInfo uint32) uintptr
	cgContextRelease           func(c uintptr)
	cgContextSetTextPosition   func(c uintptr, x, y float64)
	ctLineCreateWithAttrString func(attrString uintptr) uintptr
	ctLineGetTypographicBounds func(line uintptr, ascent, descent, leading *float64) float64
	ctLineDraw                 func(line, context uintptr)
)

func initCoreText() bool {
	ctOnce.Do(func() {
		importFramework()
		class_NSAttributedString = objc.GetClass("NSAttributedString")
		if class_NSAttributedString == 0 {
			return
		}
		cfLib, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		cgLib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		ctLib, err := purego.Dlopen("/System/Library/Frameworks/CoreText.framework/CoreText", purego.RTLD_GLOBAL)
		if err != nil {
			return
		}

		purego.RegisterLibFunc(&cfRelease, cfLib, "CFRelease")
		purego.RegisterLibFunc(&cgColorSpaceCreateDevGray, cgLib, "CGColorSpaceCreateDeviceGray")
		purego.RegisterLibFunc(&cgColorSpaceRelease, cgLib, "CGColorSpaceRelease")
		purego.RegisterLibFunc(&cgBitmapContextCreate, cgLib, "CGBitmapContextCreate")
		purego.RegisterLibFunc(&cgContextRelease, cgLib, "CGContextRelease")
		purego.RegisterLibFunc(&cgContextSetTextPosition, cgLib, "CGContextSetTextPosition")
		purego.RegisterLibFunc(&ctLineCreateWithAttrString, ctLib, "CTLineCreateWithAttributedString")
		purego.RegisterLibFunc(&ctLineGetTypographicBounds, ctLib, "CTLineGetTypographicBounds")
		purego.RegisterLibFunc(&ctLineDraw, ctLib, "CTLineDraw")
		ctOK = true
	})
	return ctOK
}

// RenderTextMask rasterizes text with the macOS bold system font at fontSize points
// into an 8-bit top-to-bottom grayscale pixel buffer (0 = background, 255 = glyph).
func RenderTextMask(text string, fontSize float64) (pixels []byte, width, height int) {
	if text == "" || fontSize <= 0 || !initCoreText() {
		return nil, 0, 0
	}

	core.Autorelease(func() {
		font := NSFont_BoldSystemFontOfSize(fontSize)
		if font.ID == 0 {
			return
		}
		white := NSColor_WhiteColor()
		if white.ID == 0 {
			return
		}

		nsStr := core.NSString_alloc().InitWithUTF8String(text)
		defer nsStr.Release()
		fontKey := core.NSString_alloc().InitWithUTF8String(NSFontAttributeName)
		defer fontKey.Release()
		colorKey := core.NSString_alloc().InitWithUTF8String(NSForegroundColorAttributeName)
		defer colorKey.Release()

		attrs := core.NSMutableDictionary_init()
		defer attrs.Release()
		attrs.SetValueForKey(fontKey, font.NSObject)
		attrs.SetValueForKey(colorKey, white.NSObject)

		attrStr := core.NSObject{
			ID: objc.ID(class_NSAttributedString).Send(macdriver.SEL_alloc).Send(sel_initWithStringAttrs, nsStr.ID, attrs.ID),
		}
		if attrStr.ID == 0 {
			return
		}
		defer attrStr.Release()

		line := ctLineCreateWithAttrString(uintptr(attrStr.ID))
		if line == 0 {
			return
		}
		defer cfRelease(line)

		var ascent, descent, leading float64
		glyphW := ctLineGetTypographicBounds(line, &ascent, &descent, &leading)
		if glyphW <= 0 || ascent+descent <= 0 {
			return
		}

		w := int(math.Ceil(glyphW)) + 2
		h := int(math.Ceil(ascent+descent)) + 2
		if w <= 0 || h <= 0 {
			return
		}

		cs := cgColorSpaceCreateDevGray()
		if cs == 0 {
			return
		}
		defer cgColorSpaceRelease(cs)

		buf := make([]byte, w*h)
		ctx := cgBitmapContextCreate(unsafe.Pointer(&buf[0]), uintptr(w), uintptr(h), 8, uintptr(w), cs, 0)
		if ctx == 0 {
			return
		}
		defer cgContextRelease(ctx)

		cgContextSetTextPosition(ctx, 1, math.Ceil(descent)+1)
		ctLineDraw(line, ctx)

		pixels = buf
		width = w
		height = h
	})

	return pixels, width, height
}
