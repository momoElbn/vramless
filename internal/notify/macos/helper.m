// VramlessNotifier is the body of Vramless.app. It shows one macOS
// notification with Vramless's own name and icon, then exits.
//
// Exit status: 0 the notification was handed to macOS; 1 it was not (the
// reason is on stderr). The Go side logs a failure; it never fails a request.
#import <Cocoa/Cocoa.h>
#import <UserNotifications/UserNotifications.h>

static void finish(int status, double afterSeconds) {
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(afterSeconds * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
        exit(status);
    });
}

static void fail(NSString *why) {
    fprintf(stderr, "Vramless notification: %s\n", why.UTF8String);
    finish(1, 0);
}

@interface AppDelegate : NSObject <NSApplicationDelegate, UNUserNotificationCenterDelegate>
@end

@implementation AppDelegate
- (void)applicationDidFinishLaunching:(NSNotification *)note {
    NSArray<NSString *> *args = NSProcessInfo.processInfo.arguments;
    NSString *body = args.count > 1 ? args[1] : @"GPU model is ready; new requests now use the GPU instead of the fallback.";
    NSString *title = args.count > 2 ? args[2] : @"Vramless";
    UNUserNotificationCenter *center = UNUserNotificationCenter.currentNotificationCenter;
    center.delegate = self;
    [center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound) completionHandler:^(BOOL granted, NSError *error) {
        if (!granted) {
            fail([NSString stringWithFormat:@"not allowed (%@). Turn on Vramless in System Settings > Notifications.", error ? error.localizedDescription : @"permission refused"]);
            return;
        }
        UNMutableNotificationContent *content = [UNMutableNotificationContent new];
        content.title = title;
        content.body = body;
        content.sound = UNNotificationSound.defaultSound;
        [center addNotificationRequest:[UNNotificationRequest requestWithIdentifier:[[NSUUID UUID] UUIDString] content:content trigger:nil] withCompletionHandler:^(NSError *addError) {
            if (addError) {
                fail(addError.localizedDescription);
                return;
            }
            // macOS shows it from here; a moment lets the banner get out first.
            finish(0, 1.0);
        }];
    }];
    // Never hang the caller: no answer from macOS is a failure.
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(8 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
        fail(@"macOS did not answer");
    });
}
- (void)userNotificationCenter:(UNUserNotificationCenter *)center willPresentNotification:(UNNotification *)notification withCompletionHandler:(void (^)(UNNotificationPresentationOptions))completionHandler {
    completionHandler(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionSound);
}
@end
int main(int argc, const char *argv[]) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        AppDelegate *delegate = [AppDelegate new];
        app.delegate = delegate;
        [app setActivationPolicy:NSApplicationActivationPolicyProhibited];
        [app run];
    }
    return 0;
}
