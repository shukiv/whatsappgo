package org.whatsappgo.app;

import android.Manifest;
import android.app.Activity;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.net.Uri;
import android.os.Build;
import android.os.PowerManager;
import android.provider.Settings;
import android.util.Base64;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.Arrays;

// Android notifications for the daemon running inside this app. The daemon
// decides what deserves one - mutes, previews and sounds are its settings -
// and calls post() from its own thread through desktop/src/main.cpp. Qt's
// event loop is stopped while the app is in the background, so nothing here
// may depend on it.
public final class Notifications
{
    static final String EXTRA_CHAT = "org.whatsappgo.chat_jid";
    private static final String EXTRA_TOKEN = "org.whatsappgo.notification_token";
    static final String CHANNEL_CONNECTION = "connection";
    private static final String CHANNEL_MESSAGES = "messages";
    private static final String CHANNEL_QUIET = "messages_quiet";
    private static final String PREFERENCES = "notifications";
    private static final int PERMISSION_REQUEST = 7301;

    private static volatile boolean appVisible;

    private Notifications() {}

    static void setAppVisible(Activity activity, boolean visible)
    {
        appVisible = visible;
        if (!visible)
            return;
        // Opening the app is reading what its notifications were about, as
        // in the phone app. The connection's own notification stays.
        manager(activity).cancelAll();
        ConnectionService.start(activity);
        prepare(activity);
    }

    static NotificationManager manager(Context context)
    {
        return (NotificationManager) context.getSystemService(Context.NOTIFICATION_SERVICE);
    }

    static int smallIcon(Context context)
    {
        int id = context.getResources().getIdentifier("ic_stat_whatsappgo", "drawable", context.getPackageName());
        return id != 0 ? id : context.getApplicationInfo().icon;
    }

    static void createChannels(Context context)
    {
        NotificationChannel messages =
            new NotificationChannel(CHANNEL_MESSAGES, "Messages", NotificationManager.IMPORTANCE_HIGH);
        NotificationChannel quiet =
            new NotificationChannel(CHANNEL_QUIET, "Messages without sound", NotificationManager.IMPORTANCE_LOW);
        NotificationChannel connection =
            new NotificationChannel(CHANNEL_CONNECTION, "Connection", NotificationManager.IMPORTANCE_MIN);
        connection.setDescription("Keeps WhatsAppGo connected so new messages arrive. It can be hidden here.");
        connection.setShowBadge(false);
        manager(context).createNotificationChannels(Arrays.asList(messages, quiet, connection));
    }

    // One notification per chat, replaced by the next message in it. Called
    // from the daemon's thread.
    public static void post(Context context, String chatJid, String title, String body, String iconPath,
                            boolean silent)
    {
        if (appVisible || chatJid == null || chatJid.isEmpty())
            return;
        Context app = context.getApplicationContext();
        createChannels(app);
        Intent open = new Intent(app, WhatsAppGoActivity.class)
            .putExtra(EXTRA_CHAT, chatJid)
            .putExtra(EXTRA_TOKEN, token(app))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        PendingIntent pending = PendingIntent.getActivity(app, chatJid.hashCode(), open,
            PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder builder = new Notification.Builder(app, silent ? CHANNEL_QUIET : CHANNEL_MESSAGES)
            .setSmallIcon(smallIcon(app))
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(new Notification.BigTextStyle().bigText(body))
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setContentIntent(pending)
            .setAutoCancel(true)
            .setShowWhen(true)
            .setWhen(System.currentTimeMillis());
        if (iconPath != null && !iconPath.isEmpty()) {
            Bitmap avatar = BitmapFactory.decodeFile(iconPath);
            if (avatar != null)
                builder.setLargeIcon(avatar);
        }
        manager(app).notify(chatJid, 1, builder.build());
    }

    // The same, from the daemon when the window is not running
    // (cmd/whatsappd/jni_android.c). The texts come as UTF-8: JNI's own
    // strings are modified UTF-8, which an emoji is not.
    public static void postUtf8(Context context, byte[] chatJid, byte[] title, byte[] body, byte[] iconPath,
                                boolean silent)
    {
        post(context, new String(chatJid, StandardCharsets.UTF_8), new String(title, StandardCharsets.UTF_8),
             new String(body, StandardCharsets.UTF_8), new String(iconPath, StandardCharsets.UTF_8), silent);
    }

    // A secret of this install's, which only this app's notifications carry.
    // The activity is exported, as a launcher's must be, so any app can start
    // it with a chat extra; one without the secret is ignored.
    private static synchronized String token(Context context)
    {
        SharedPreferences preferences = context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE);
        String token = preferences.getString("intent_token", null);
        if (token == null) {
            byte[] random = new byte[32];
            new SecureRandom().nextBytes(random);
            token = Base64.encodeToString(random, Base64.NO_WRAP | Base64.URL_SAFE);
            preferences.edit().putString("intent_token", token).commit();
        }
        return token;
    }

    // The chat a tapped notification opened the app for, handed out once.
    public static String takeChat(Context context)
    {
        if (!(context instanceof Activity))
            return "";
        Intent intent = ((Activity) context).getIntent();
        String chat = intent == null ? null : intent.getStringExtra(EXTRA_CHAT);
        if (chat == null)
            return "";
        String given = intent.getStringExtra(EXTRA_TOKEN);
        intent.removeExtra(EXTRA_CHAT);
        intent.removeExtra(EXTRA_TOKEN);
        if (given == null || !MessageDigest.isEqual(given.getBytes(StandardCharsets.UTF_8),
                                                     token(context).getBytes(StandardCharsets.UTF_8)))
            return "";
        if (chat.length() > 128 || !chat.matches("[0-9A-Za-z._:-]+@[0-9A-Za-z.]+"))
            return "";
        return chat;
    }

    // Asks, once each, for what notifications need: the permission to post
    // them (Android 13 and later), then leave to keep the connection open
    // while the phone sleeps. WhatsApp itself is woken by Google's push
    // service; this app has only its own connection.
    private static void prepare(Activity activity)
    {
        SharedPreferences asked = activity.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE);
        if (Build.VERSION.SDK_INT >= 33
                && activity.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                       != PackageManager.PERMISSION_GRANTED) {
            if (!asked.getBoolean("notifications", false)) {
                asked.edit().putBoolean("notifications", true).apply();
                activity.requestPermissions(new String[] {Manifest.permission.POST_NOTIFICATIONS},
                                            PERMISSION_REQUEST);
            }
            return;
        }
        PowerManager power = (PowerManager) activity.getSystemService(Context.POWER_SERVICE);
        if (power == null || power.isIgnoringBatteryOptimizations(activity.getPackageName())
                || asked.getBoolean("battery", false))
            return;
        asked.edit().putBoolean("battery", true).apply();
        try {
            activity.startActivity(new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                                              Uri.parse("package:" + activity.getPackageName())));
        } catch (RuntimeException ignored) {
            // A phone without that screen keeps the default.
        }
    }
}
