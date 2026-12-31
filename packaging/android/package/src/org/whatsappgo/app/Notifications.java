package org.whatsappgo.app;

import android.Manifest;
import android.app.Activity;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Person;
import android.app.RemoteInput;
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

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;

import org.json.JSONException;
import org.json.JSONObject;

// Android notifications for the daemon running inside this app. The daemon
// decides what deserves one - mutes, previews and sounds are its settings -
// and calls post() from its own thread through desktop/src/main.cpp. Qt's
// event loop is stopped while the app is in the background, so nothing here
// may depend on it.
public final class Notifications
{
    static final String EXTRA_CHAT = "org.whatsappgo.chat_jid";
    static final String EXTRA_SOCKET = "org.whatsappgo.socket";
    static final String EXTRA_SIGNATURE = "org.whatsappgo.signature";
    static final String KEY_REPLY = "org.whatsappgo.reply";
    static final String ACTION_REPLY = "org.whatsappgo.action.REPLY";
    static final String ACTION_READ = "org.whatsappgo.action.READ";
    static final String ACTION_MUTE = "org.whatsappgo.action.MUTE";
    static final String ACTION_DISMISS = "org.whatsappgo.action.DISMISS";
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

    // What each chat's notification shows, until the app is opened, the chat
    // is read or muted from it, or it is put away. Read and written from the
    // daemon's threads and from NotificationActions.
    private static final class Line
    {
        final String sender; // null: this account's own reply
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
    private static final class Chat
    {
        String title = "";
        String icon = "";
        // The daemon the notification came from, which its actions go to.
        String socket = "";
        boolean group;
        boolean silent;
        final List<Line> lines = new ArrayList<>();
    }
    // Keyed by account and chat: two accounts may share a chat.
    private static final Map<String, Chat> unread = new HashMap<>();

    private static String keyOf(String socket, String chatJid)
    {
        return socket + "\n" + chatJid;
    }

    // The notification's tag: the chat, and the account's socket when there is
    // one, so the same chat in two accounts gets two notifications.
    private static String tagOf(String socket, String chatJid)
    {
        return socket.isEmpty() ? chatJid : socket + "|" + chatJid;
    }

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
    // notification is a JSON object, androidNotification in
    // cmd/whatsappd/android.go. Called from the daemon's thread.
    public static void post(Context context, String notification)
    {
        JSONObject n;
        try {
            n = new JSONObject(notification);
        } catch (JSONException malformed) {
            return;
        }
        String chatJid = n.optString("chat");
        if (appVisible || !validChat(chatJid))
            return;
        // Bounded, so seven of them stay well under Binder's limit.
        String title = clip(n.optString("title"), 128);
        String text = n.optString("text");
        String said = clip(text.isEmpty() ? n.optString("body") : text, 1024);
        boolean group = n.optBoolean("group");
        String sender = n.optString("sender");
        String writer = group && !sender.isEmpty() ? clip(sender, 128) : title;
        // Two writers may share a name; their addresses tell them apart.
        String senderJid = n.optString("sender_jid");
        String key = group && !senderJid.isEmpty() ? senderJid : chatJid;
        String socket = n.optString("socket");
        synchronized (unread) {
            Chat chat = unread.get(keyOf(socket, chatJid));
            if (chat == null) {
                chat = new Chat();
                unread.put(keyOf(socket, chatJid), chat);
            }
            chat.title = title;
            chat.icon = n.optString("icon");
            chat.socket = socket;
            chat.group = group;
            chat.silent = n.optBoolean("silent");
            chat.lines.add(new Line(writer, key, said, System.currentTimeMillis()));
            while (chat.lines.size() > KEPT)
                chat.lines.remove(0);
        }
        show(context.getApplicationContext(), socket, chatJid, false);
    }

    // Posts a chat's notification from what is kept for it, and the summary.
    // quietly: put back after one of its actions, which must not ring again.
    static void show(Context app, String socket, String chatJid, boolean quietly)
    {
        Chat chat;
        List<Line> lines;
        synchronized (unread) {
            chat = unread.get(keyOf(socket, chatJid));
            if (chat == null) {
                // Nothing kept, as after the app was restarted: the
                // notification has nothing left to say.
                manager(app).cancel(tagOf(socket, chatJid), 1);
                summarize(app);
                return;
            }
            lines = new ArrayList<>(chat.lines);
        }
        createChannels(app);
        Intent open = new Intent(app, WhatsAppGoActivity.class)
            .putExtra(EXTRA_CHAT, chatJid)
            .putExtra(EXTRA_TOKEN, token(app))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        // One intent per notification: with a request code alone, two chats
        // whose codes collide would share one, and a tap open the other.
        if (Build.VERSION.SDK_INT >= 29)
            open.setIdentifier(tagOf(socket, chatJid));
        PendingIntent pending = PendingIntent.getActivity(app, chatJid.hashCode(), open,
            PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        // Small and compressed: every message carries its writer's picture
        // into the notification, which must stay well under Binder's 1 MB.
        Bitmap picture = square(chat.icon);
        Icon pictureIcon = picture != null ? compressed(picture, Bitmap.CompressFormat.JPEG) : null;
        Notification.MessagingStyle style = new Notification.MessagingStyle(new Person.Builder().setName("You").build())
            .setConversationTitle(chat.group ? chat.title : null)
            .setGroupConversation(chat.group);
        for (Line line : lines) {
            Person writer = null;
            if (line.sender != null) {
                Person.Builder writerBuilder = new Person.Builder().setName(line.sender).setKey(line.key);
                // A one-to-one chat's picture is its writer's.
                if (!chat.group && pictureIcon != null)
                    writerBuilder.setIcon(pictureIcon);
                writer = writerBuilder.build();
            }
            style.addMessage(line.text, line.when, writer);
        }
        Line last = lines.get(lines.size() - 1);
        Notification.Builder builder = new Notification.Builder(app, chat.silent ? CHANNEL_QUIET : CHANNEL_MESSAGES)
            .setSmallIcon(smallIcon(app))
            .setColor(ACCENT)
            .setContentTitle(chat.title)
            .setContentText(chat.group && last.sender != null ? last.sender + ": " + last.text : last.text)
            .setStyle(style)
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setContentIntent(pending)
            .setDeleteIntent(action(app, ACTION_DISMISS, chatJid, chat.socket, false))
            .setGroup(GROUP)
            .setAutoCancel(true)
            .setOnlyAlertOnce(quietly)
            .setShowWhen(true)
            .setWhen(last.when);
        if (picture != null)
            builder.setLargeIcon(compressed(round(picture), Bitmap.CompressFormat.PNG));
        // As WhatsApp's: answer, mark read or mute without opening the app.
        if (!chat.socket.isEmpty() && answerable(chatJid)) {
            Icon actionIcon = Icon.createWithResource(app, smallIcon(app));
            builder.setActions(
                new Notification.Action.Builder(actionIcon, "Reply", action(app, ACTION_REPLY, chatJid, chat.socket, true))
                    .addRemoteInput(new RemoteInput.Builder(KEY_REPLY).setLabel("Reply").build())
                    .setSemanticAction(Notification.Action.SEMANTIC_ACTION_REPLY)
                    .build(),
                new Notification.Action.Builder(actionIcon, "Mark as read", action(app, ACTION_READ, chatJid, chat.socket, false))
                    .setSemanticAction(Notification.Action.SEMANTIC_ACTION_MARK_AS_READ)
                    .build(),
                new Notification.Action.Builder(actionIcon, "Mute", action(app, ACTION_MUTE, chatJid, chat.socket, false))
                    .setSemanticAction(Notification.Action.SEMANTIC_ACTION_MUTE)
                    .build());
        }
        manager(app).notify(tagOf(socket, chatJid), 1, builder.build());
        summarize(app);
    }

    // The summary heads the bundle and is all a watch or a crowded shade
    // shows. It stays silent: the chat's own notification made the sound.
    private static void summarize(Context app)
    {
        int waiting = 0;
        synchronized (unread) {
            for (Chat chat : unread.values())
                for (Line line : chat.lines)
                    if (line.sender != null)
                        waiting++;
        }
        if (waiting == 0) {
            manager(app).cancel(SUMMARY_TAG, 1);
            return;
        }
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
        manager(app).notify(SUMMARY_TAG, 1, summary);
    }

    // After Reply: the answer joins the conversation, marked when it failed.
    static void replied(Context app, String socket, String chatJid, String text, boolean sent)
    {
        synchronized (unread) {
            Chat chat = unread.get(keyOf(socket, chatJid));
            if (chat == null) {
                // Forgotten, as after the app was restarted: the words are
                // still shown, so an answer that was not sent is not lost.
                chat = new Chat();
                chat.title = "WhatsAppGo";
                chat.socket = socket;
                chat.silent = true;
                unread.put(keyOf(socket, chatJid), chat);
            }
            chat.lines.add(new Line(null, null, clip(sent ? text : text + " (not sent)", 1024), System.currentTimeMillis()));
            while (chat.lines.size() > KEPT)
                chat.lines.remove(0);
        }
        show(app, socket, chatJid, true);
    }

    // The chat was read or muted from its notification, or the notification
    // was put away: nothing of it is kept any longer.
    static void forget(Context app, String socket, String chatJid, boolean cancel)
    {
        synchronized (unread) {
            unread.remove(keyOf(socket, chatJid));
        }
        if (cancel)
            manager(app).cancel(tagOf(socket, chatJid), 1);
        summarize(app);
    }

    // A broadcast to NotificationActions for one chat's notification. The
    // signature binds the action, the chat and the daemon together: Reply's
    // intent is mutable, so that Android can add the typed answer, and an
    // extra added to it must not be able to send that answer elsewhere.
    private static PendingIntent action(Context app, String name, String chatJid, String socket, boolean mutable)
    {
        // The data makes each action of each chat of each account an intent of
        // its own. A request code alone can collide, and FLAG_UPDATE_CURRENT
        // would then hand one chat's Reply the other chat's extras.
        Intent intent = new Intent(app, NotificationActions.class)
            .setAction(name)
            .setData(new Uri.Builder().scheme("whatsappgo-notification").authority("action")
                         .appendPath(name).appendPath(socket).appendPath(chatJid).build())
            .putExtra(EXTRA_CHAT, chatJid)
            .putExtra(EXTRA_SOCKET, socket)
            .putExtra(EXTRA_SIGNATURE, sign(app, name, chatJid, socket));
        int flags = PendingIntent.FLAG_UPDATE_CURRENT
            | (mutable ? (Build.VERSION.SDK_INT >= 31 ? PendingIntent.FLAG_MUTABLE : 0) : PendingIntent.FLAG_IMMUTABLE);
        return PendingIntent.getBroadcast(app, 0, intent, flags);
    }

    private static String sign(Context app, String name, String chatJid, String socket)
    {
        try {
            Mac mac = Mac.getInstance("HmacSHA256");
            mac.init(new SecretKeySpec(token(app).getBytes(StandardCharsets.UTF_8), "HmacSHA256"));
            byte[] signature = mac.doFinal((name + "\n" + chatJid + "\n" + socket).getBytes(StandardCharsets.UTF_8));
            return Base64.encodeToString(signature, Base64.NO_WRAP | Base64.URL_SAFE);
        } catch (GeneralSecurityException impossible) {
            return "";
        }
    }

    static boolean signed(Context app, String name, String chatJid, String socket, String signature)
    {
        if (name == null || chatJid == null || socket == null || signature == null)
            return false;
        String expected = sign(app, name, chatJid, socket);
        return !expected.isEmpty() && MessageDigest.isEqual(expected.getBytes(StandardCharsets.UTF_8),
                                                             signature.getBytes(StandardCharsets.UTF_8));
    }

    static boolean validChat(String chat)
    {
        return chat != null && chat.length() <= 128 && chat.matches("[0-9A-Za-z._:-]+@[0-9A-Za-z.]+");
    }

    // A daemon's socket is under the app's own run directory, where the
    // window puts the daemons (desktop/src/main.cpp): run/whatsappgo/ today.
    static boolean validSocket(Context app, String socket)
    {
        if (socket == null || !socket.endsWith(".sock"))
            return false;
        try {
            String run = new File(app.getFilesDir(), "run").getCanonicalPath() + File.separator;
            return new File(socket).getCanonicalPath().startsWith(run);
        } catch (IOException unreadable) {
            return false;
        }
    }

    // A chat one can answer: a person or a group. Not a status, a channel or
    // a call's own notification address.
    static boolean answerable(String chat)
    {
        return chat.endsWith("@s.whatsapp.net") || chat.endsWith("@lid") || chat.endsWith("@g.us");
    }

    // At most max characters, not splitting a character in two.
    static String clip(String text, int max)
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
        if (!validChat(chat))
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
