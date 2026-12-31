package org.whatsappgo.app;

import android.Manifest;
import android.app.Activity;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Person;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.BitmapShader;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Shader;
import android.graphics.drawable.Icon;
import android.net.Uri;
import android.os.Build;
import android.os.PowerManager;
import android.provider.Settings;
import android.util.Base64;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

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
    // WhatsApp's green, which tints the notification's icon and actions.
    private static final int ACCENT = 0xFF21C063;
    // The per-chat notifications are bundled under one summary, as WhatsApp's.
    private static final String GROUP = "org.whatsappgo.messages";
    private static final String SUMMARY_TAG = "org.whatsappgo.summary";
    // A chat's notification lists its latest messages, at most this many.
    private static final int KEPT = 7;

    private static volatile boolean appVisible;

    // What each chat's notification shows, until the app is opened. Read and
    // written from the daemon's threads.
    private static final class Line
    {
        final String sender;
        final String key;
        final String text;
        final long when;
        Line(String sender, String key, String text, long when)
        {
            this.sender = sender;
            this.key = key;
            this.text = text;
            this.when = when;
        }
    }
    private static final Map<String, List<Line>> unread = new HashMap<>();

    private Notifications() {}

    static void setAppVisible(Activity activity, boolean visible)
    {
        appVisible = visible;
        if (!visible)
            return;
        // Opening the app is reading what its notifications were about, as
        // in the phone app. The connection's own notification stays.
        synchronized (unread) {
            unread.clear();
        }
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

    // One notification per chat, a conversation as in WhatsApp's app: each
    // message beside its writer, the latest few kept, replaced as more come.
    // Called from the daemon's thread.
    public static void post(Context context, String chatJid, String title, String body, String iconPath,
                            boolean silent, String sender, String senderJid, String text, boolean group)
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
        long now = System.currentTimeMillis();
        // Bounded, so seven of them stay well under Binder's limit.
        String said = clip(text == null || text.isEmpty() ? body : text, 1024);
        String writer = clip(group && sender != null && !sender.isEmpty() ? sender : title, 128);
        // Two writers may share a name; their addresses tell them apart.
        String key = group && senderJid != null && !senderJid.isEmpty() ? senderJid : chatJid;
        List<Line> lines;
        int waiting = 0;
        synchronized (unread) {
            List<Line> kept = unread.get(chatJid);
            if (kept == null) {
                kept = new ArrayList<>();
                unread.put(chatJid, kept);
            }
            kept.add(new Line(writer, key, said, now));
            while (kept.size() > KEPT)
                kept.remove(0);
            lines = new ArrayList<>(kept);
            for (List<Line> chat : unread.values())
                waiting += chat.size();
        }
        // Small and compressed: every message carries its writer's picture
        // into the notification, which must stay well under Binder's 1 MB.
        Bitmap picture = square(iconPath);
        Icon pictureIcon = picture != null ? compressed(picture, Bitmap.CompressFormat.JPEG) : null;
        Notification.MessagingStyle style = new Notification.MessagingStyle(new Person.Builder().setName("You").build())
            .setConversationTitle(group ? title : null)
            .setGroupConversation(group);
        for (Line line : lines) {
            Person.Builder writerBuilder = new Person.Builder().setName(line.sender).setKey(line.key);
            // A one-to-one chat's picture is its writer's.
            if (!group && pictureIcon != null)
                writerBuilder.setIcon(pictureIcon);
            style.addMessage(line.text, line.when, writerBuilder.build());
        }
        Notification.Builder builder = new Notification.Builder(app, silent ? CHANNEL_QUIET : CHANNEL_MESSAGES)
            .setSmallIcon(smallIcon(app))
            .setColor(ACCENT)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(style)
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setContentIntent(pending)
            .setGroup(GROUP)
            .setAutoCancel(true)
            .setShowWhen(true)
            .setWhen(now);
        if (picture != null)
            builder.setLargeIcon(compressed(round(picture), Bitmap.CompressFormat.PNG));
        NotificationManager manager = manager(app);
        manager.notify(chatJid, 1, builder.build());
        // The summary heads the bundle and is all a watch or a crowded shade
        // shows. It stays silent: the chat's own notification made the sound.
        Notification summary = new Notification.Builder(app, CHANNEL_QUIET)
            .setSmallIcon(smallIcon(app))
            .setColor(ACCENT)
            .setContentTitle("WhatsAppGo")
            .setContentText(waiting == 1 ? "1 new message" : waiting + " new messages")
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setContentIntent(PendingIntent.getActivity(app, 0,
                new Intent(app, WhatsAppGoActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP),
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE))
            .setGroup(GROUP)
            .setGroupSummary(true)
            .setGroupAlertBehavior(Notification.GROUP_ALERT_CHILDREN)
            .setAutoCancel(true)
            .build();
        manager.notify(SUMMARY_TAG, 1, summary);
    }

    // At most max characters, not splitting a character in two.
    private static String clip(String text, int max)
    {
        if (text == null)
            return "";
        if (text.length() <= max)
            return text;
        int end = Character.isHighSurrogate(text.charAt(max - 1)) ? max - 1 : max;
        return text.substring(0, end) + "\u2026";
    }

    // A chat's picture, its middle square at most PICTURE pixels across;
    // null when there is none or it does not decode.
    private static final int PICTURE = 128;
    private static Bitmap square(String path)
    {
        if (path == null || path.isEmpty())
            return null;
        Bitmap source = BitmapFactory.decodeFile(path);
        if (source == null)
            return null;
        int side = Math.min(source.getWidth(), source.getHeight());
        Bitmap middle = Bitmap.createBitmap(source, (source.getWidth() - side) / 2, (source.getHeight() - side) / 2, side, side);
        return side > PICTURE ? Bitmap.createScaledBitmap(middle, PICTURE, PICTURE, true) : middle;
    }

    // The picture cut to a circle, as WhatsApp's notifications show it.
    private static Bitmap round(Bitmap square)
    {
        int side = square.getWidth();
        Bitmap circle = Bitmap.createBitmap(side, side, Bitmap.Config.ARGB_8888);
        Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        paint.setShader(new BitmapShader(square, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP));
        new Canvas(circle).drawCircle(side / 2f, side / 2f, side / 2f, paint);
        return circle;
    }

    private static Icon compressed(Bitmap bitmap, Bitmap.CompressFormat format)
    {
        java.io.ByteArrayOutputStream bytes = new java.io.ByteArrayOutputStream();
        bitmap.compress(format, 85, bytes);
        byte[] data = bytes.toByteArray();
        return Icon.createWithData(data, 0, data.length);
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
