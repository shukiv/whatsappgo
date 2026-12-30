// The daemon started from Java, for when the window is not running.
//
// Qt ends the app's process when its window is closed or swiped away, and the
// connection with it. Android then starts ConnectionService again in a new
// process with no window, and the service starts the daemon through
// startDaemon here. Without Qt there is no notification handler, so the
// daemon posts through Notifications.postUtf8 instead (see android.go).

#include <jni.h>
#include <stdlib.h>
#include <string.h>
#include <android/log.h>

#include "_cgo_export.h"

static JavaVM *whatsappgo_vm;
static jobject whatsappgo_context;
static jclass whatsappgo_notifications;
static jmethodID whatsappgo_post_utf8;

// Java's own UTF-8 decoder: JNI's NewStringUTF takes modified UTF-8, which an
// emoji in a name or a message is not.
static jbyteArray whatsappgo_bytes(JNIEnv *env, const char *text)
{
    const jsize length = text ? (jsize)strlen(text) : 0;
    jbyteArray array = (*env)->NewByteArray(env, length);
    if (array && length > 0)
        (*env)->SetByteArrayRegion(env, array, 0, length, (const jbyte *)text);
    return array;
}

int whatsappgo_java_ready(void)
{
    return __atomic_load_n(&whatsappgo_post_utf8, __ATOMIC_ACQUIRE) != NULL;
}

// Posts a notification through Java. It is called on one of the daemon's
// threads, which Java does not know, so the thread is attached for the call.
// Returns 1 when it was posted.
int whatsappgo_java_notify(const char *chat, const char *title, const char *body, const char *icon, int silent)
{
    jmethodID post = __atomic_load_n(&whatsappgo_post_utf8, __ATOMIC_ACQUIRE);
    if (post == NULL)
        return 0;
    JNIEnv *env = NULL;
    int attached = 0;
    if ((*whatsappgo_vm)->GetEnv(whatsappgo_vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
        if ((*whatsappgo_vm)->AttachCurrentThread(whatsappgo_vm, &env, NULL) != JNI_OK)
            return 0;
        attached = 1;
    }
    jbyteArray texts[4] = {
        whatsappgo_bytes(env, chat), whatsappgo_bytes(env, title),
        whatsappgo_bytes(env, body), whatsappgo_bytes(env, icon),
    };
    int posted = 0;
    if (texts[0] && texts[1] && texts[2] && texts[3]) {
        (*env)->CallStaticVoidMethod(env, whatsappgo_notifications, post, whatsappgo_context,
                                     texts[0], texts[1], texts[2], texts[3], (jboolean)(silent != 0));
        posted = 1;
    }
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionDescribe(env);
        (*env)->ExceptionClear(env);
        posted = 0;
    }
    for (int i = 0; i < 4; ++i) {
        if (texts[i])
            (*env)->DeleteLocalRef(env, texts[i]);
    }
    if (attached)
        (*whatsappgo_vm)->DetachCurrentThread(whatsappgo_vm);
    return posted;
}

// ConnectionService.startDaemon(Context, String profile, String dataHome,
// String cacheHome, String runtimeDir): 0 when the daemon runs.
JNIEXPORT jint JNICALL Java_org_whatsappgo_app_ConnectionService_startDaemon(
    JNIEnv *env, jclass service, jobject context, jstring profile, jstring dataHome, jstring cacheHome,
    jstring runtimeDir)
{
    (void)service;
    if (!whatsappgo_java_ready()) {
        // Called on Java's main thread, whose class loader finds the app's
        // classes; the daemon's threads would not.
        jclass found = (*env)->FindClass(env, "org/whatsappgo/app/Notifications");
        jmethodID post = found ? (*env)->GetStaticMethodID(env, found, "postUtf8",
                                                           "(Landroid/content/Context;[B[B[B[BZ)V")
                               : NULL;
        if ((*env)->ExceptionCheck(env)) {
            (*env)->ExceptionDescribe(env);
            (*env)->ExceptionClear(env);
            post = NULL;
        }
        if (post != NULL && (*env)->GetJavaVM(env, &whatsappgo_vm) == JNI_OK) {
            whatsappgo_context = (*env)->NewGlobalRef(env, context);
            whatsappgo_notifications = (jclass)(*env)->NewGlobalRef(env, found);
            __atomic_store_n(&whatsappgo_post_utf8, post, __ATOMIC_RELEASE);
        } else {
            __android_log_write(ANDROID_LOG_WARN, "whatsappd", "notifications cannot be posted without the window");
        }
        if (found)
            (*env)->DeleteLocalRef(env, found);
    }
    jstring texts[4] = {profile, dataHome, cacheHome, runtimeDir};
    const char *chars[4] = {NULL, NULL, NULL, NULL};
    int complete = 1;
    for (int i = 0; i < 4; ++i) {
        chars[i] = texts[i] ? (*env)->GetStringUTFChars(env, texts[i], NULL) : NULL;
        if (chars[i] == NULL)
            complete = 0;
    }
    jint result = complete ? WhatsAppGoStartDaemon((char *)chars[0], (char *)chars[1], (char *)chars[2],
                                                   (char *)chars[3])
                           : -1;
    for (int i = 0; i < 4; ++i) {
        if (chars[i])
            (*env)->ReleaseStringUTFChars(env, texts[i], chars[i]);
    }
    return result;
}
