#import <Cocoa/Cocoa.h>
#import "_cgo_export.h"

@interface ShieldController : NSObject
@property(nonatomic, retain) NSStatusItem *item;
@property(nonatomic) BOOL waiting;
@end

static ShieldController *shield;

@implementation ShieldController
- (void)clicked:(id)sender {
    if (self.waiting) return;
    self.waiting = YES;
    requestShieldMenu();
}

- (void)quit:(NSAppleEventDescriptor *)event reply:(NSAppleEventDescriptor *)reply {
    // macOS gives a reason only when the session ends.
    quitEvent([event attributeDescriptorForKeyword:kAEQuitReason] != nil);
}

// The app is shown again, from the shield or by opening it once more.
- (void)shown:(NSNotification *)note {
    shieldShown();
    if (NSApp.activationPolicy == NSApplicationActivationPolicyRegular) return;
    [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
    [NSApp activateIgnoringOtherApps:YES];
}

- (void)performItem:(NSMenuItem *)sender {
    NSArray *args = sender.representedObject;
    shieldAction((char *)[args[0] UTF8String], (char *)[args[1] UTF8String]);
}

- (NSMenuItem *)add:(NSString *)title to:(NSMenu *)menu action:(NSString *)action list:(NSString *)key {
    NSMenuItem *row = [menu addItemWithTitle:title action:@selector(performItem:) keyEquivalent:@""];
    row.target = self;
    row.representedObject = @[action, key];
    return row;
}

- (void)populate:(NSMenu *)menu data:(NSDictionary *)data {
    [self add:data[@"Open"] to:menu action:@"open" list:@""].keyEquivalent = @"o";
    if ([data[@"Ready"] boolValue])
        [self add:data[@"New"] to:menu action:@"new" list:@""];
    for (NSString *group in @[@"On", @"Off"]) {
        BOOL active = [group isEqual:@"On"];
        NSArray *lists = data[group];
        if (!active && !lists.count) continue;
        [menu addItem:[NSMenuItem separatorItem]];
        [menu addItemWithTitle:data[active ? @"Active" : @"Inactive"] action:nil keyEquivalent:@""];
        if (!lists.count) [menu addItemWithTitle:data[@"Empty"] action:nil keyEquivalent:@""];
        for (NSDictionary *list in lists) {
            NSMenuItem *row = [menu addItemWithTitle:list[@"Name"] action:nil keyEquivalent:@""];
            unsigned rgb = 0x888888;
            NSString *color = list[@"Color"];
            if (color.length == 7) [[NSScanner scannerWithString:[color substringFromIndex:1]] scanHexInt:&rgb];
            row.image = [NSImage imageWithSize:NSMakeSize(14,14) flipped:NO drawingHandler:^BOOL(NSRect rect) {
                [[NSColor colorWithSRGBRed:(rgb>>16)/255.0 green:((rgb>>8)&255)/255.0 blue:(rgb&255)/255.0 alpha:1] set];
                NSBezierPath *dot = [NSBezierPath bezierPathWithOvalInRect:NSInsetRect(rect,2,2)];
                if (active) [dot fill]; else [dot stroke];
                return YES;
            }];
            NSMenu *sub = [[[NSMenu alloc] initWithTitle:row.title] autorelease];
            [sub addItemWithTitle:list[@"Status"] action:nil keyEquivalent:@""];
            [self add:data[@"Add"] to:sub action:@"add" list:list[@"ID"]];
            [self add:data[@"List"] to:sub action:@"list" list:list[@"ID"]];
            row.submenu = sub;
        }
    }
    [menu addItem:[NSMenuItem separatorItem]];
    [self add:data[@"Update"] to:menu action:@"update" list:@""];
    // Without an action the item is grey, as while the padlock is locked.
    NSMenuItem *remove = [self add:data[@"Uninstall"] to:menu action:@"uninstall" list:@""];
    if (![data[@"Unlocked"] boolValue]) remove.action = nil;
    [menu addItem:[NSMenuItem separatorItem]];
    [menu addItemWithTitle:data[@"About"] action:@selector(orderFrontStandardAboutPanel:) keyEquivalent:@""].target = NSApp;
}
@end

// The shape of LOGO in frontend/base.js, 48 by 54, as an outline with a filled moon.
// As a template image it gets its color from macOS, to suit the menu bar.
static NSImage *moonShield(void) {
    NSImage *image = [NSImage imageWithSize:NSMakeSize(16, 18) flipped:YES drawingHandler:^BOOL(NSRect rect) {
        [NSGraphicsContext saveGraphicsState];
        NSAffineTransform *scale = [NSAffineTransform transform];
        [scale scaleBy:rect.size.height / 54.0];
        [scale concat];

        NSBezierPath *path = [NSBezierPath bezierPath];
        [path moveToPoint:NSMakePoint(24, 1)];
        [path lineToPoint:NSMakePoint(46, 9)];
        [path lineToPoint:NSMakePoint(46, 24)];
        [path curveToPoint:NSMakePoint(24, 53) controlPoint1:NSMakePoint(46, 38) controlPoint2:NSMakePoint(37, 47)];
        [path curveToPoint:NSMakePoint(2, 24) controlPoint1:NSMakePoint(11, 47) controlPoint2:NSMakePoint(2, 38)];
        [path lineToPoint:NSMakePoint(2, 9)];
        [path closePath];

        // The clip leaves the inner half of the line: 4.5 here, 1.5 points on screen.
        [NSColor.blackColor set];
        [path addClip];
        path.lineWidth = 9;
        [path stroke];

        // The logo's moon, 15 percent larger and centered: a circle less the one that
        // covers it. The angles are where the two circles meet.
        NSBezierPath *moon = [NSBezierPath bezierPath];
        [moon appendBezierPathWithArcWithCenter:NSMakePoint(24.69, 26) radius:12.65 startAngle:26.61 endAngle:264.00 clockwise:NO];
        [moon appendBezierPathWithArcWithCenter:NSMakePoint(32.165, 20.825) radius:11.5 startAngle:220.09 endAngle:70.53 clockwise:YES];
        [moon closePath];
        [moon fill];
        [NSGraphicsContext restoreGraphicsState];
        return YES;
    }];
    image.template = YES;
    image.accessibilityDescription = @"Extra Blocker";
    return image;
}

void leaveSwitcher(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
    });
}

void installShield(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        shield = [ShieldController new];
        shield.item = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
        NSStatusBarButton *button = shield.item.button;
        button.image = moonShield();
        button.toolTip = @"Extra Blocker";
        button.target = shield;
        button.action = @selector(clicked:);
        [NSNotificationCenter.defaultCenter addObserver:shield selector:@selector(shown:)
            name:NSApplicationDidUnhideNotification object:nil];
        [NSAppleEventManager.sharedAppleEventManager setEventHandler:shield andSelector:@selector(quit:reply:)
            forEventClass:kCoreEventClass andEventID:kAEQuitApplication];
    });
}

void showShieldMenu(const char *json) {
    NSData *bytes = [[NSData alloc] initWithBytes:json length:strlen(json)];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSDictionary *data = [NSJSONSerialization JSONObjectWithData:bytes options:0 error:NULL];
        NSMenu *menu = [[[NSMenu alloc] initWithTitle:@"Extra Blocker"] autorelease];
        [shield populate:menu data:data];
        NSStatusBarButton *button = shield.item.button;
        [button highlight:YES];
        [menu popUpMenuPositioningItem:nil atLocation:NSMakePoint(0, button.isFlipped ? NSMaxY(button.bounds) : NSMinY(button.bounds)) inView:button];
        [button highlight:NO];
        shield.waiting = NO;
    });
    [bytes release];
}
