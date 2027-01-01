package org.whatsappgo.app;

import android.app.RemoteInput;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.Bundle;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;

import org.json.JSONException;
import org.json.JSONObject;

// The actions on a message notification - Reply, Mark as read, Mute - and its
// dismissal. Not exported, and every intent is signed by Notifications, so
// only this app's own notifications reach the daemon through here. Qt's event
// loop is stopped while the app is in the background, so the request goes to
// the daemon's socket straight from Java, as the window's own requests do.
public final class NotificationActions extends BroadcastReceiver
{
    // An answer typed into a notification; longer ones are not sent.
    private static final int REPLY_MAX = 4096;
    // A notification action's broadcast has about ten seconds.
    private static final int WAIT_MILLIS = 8000;
    // WhatsApp's app mutes from a notification for eight hours.
    private static final int MUTE_SECONDS = 8 * 60 * 60;

    @Override
    public void onReceive(Context context, Intent intent)
    {
        final Context app = context.getApplicationContext();
        final String action = intent.getAction();
        final String chat = intent.getStringExtra(Notifications.EXTRA_CHAT);
        final String socket = intent.getStringExtra(Notifications.EXTRA_SOCKET);
        if (!Notifications.signed(app, action, chat, socket, intent.getStringExtra(Notifications.EXTRA_SIGNATURE))
                || !Notifications.validChat(chat))
            return;
        if (Notifications.ACTION_DISMISS.equals(action)) {
            Notifications.forget(app, socket, chat, false);
            return;
        }
        final boolean reply = Notifications.ACTION_REPLY.equals(action);
        String typed = "";
        if (reply) {
            Bundle results = RemoteInput.getResultsFromIntent(intent);
            CharSequence answer = results == null ? null : results.getCharSequence(Notifications.KEY_REPLY);
            typed = answer == null ? "" : answer.toString().trim();
        }
        // Every way out puts the notification back: a Reply spins until it is.
        if (!Notifications.validSocket(app, socket) || !Notifications.answerable(chat)
                || (reply && (typed.isEmpty() || typed.length() > REPLY_MAX))) {
            if (reply && !typed.isEmpty())
                Notifications.replied(app, socket, chat, Notifications.clip(typed, 1024), false);
            else
                Notifications.show(app, socket, chat, true);
            return;
        }
        final String text = typed;
        final PendingResult pending = goAsync();
        new Thread(() -> {
            try {
                JSONObject params = new JSONObject().put("chat_jid", chat);
                String method;
                if (reply) {
                    method = "message.send";
                    params.put("text", text);
                } else if (Notifications.ACTION_READ.equals(action)) {
                    method = "chat.set_read";
                    params.put("value", true);
                } else if (Notifications.ACTION_MUTE.equals(action)) {
                    method = "chat.mute";
                    params.put("value", true).put("duration_seconds", MUTE_SECONDS);
                } else {
                    return;
                }
                boolean done = call(socket, method, params);
                if (reply)
                    Notifications.replied(app, socket, chat, text, done);
                else if (done)
                    Notifications.forget(app, socket, chat, true);
                else
                    Notifications.show(app, socket, chat, true);
            } catch (JSONException impossible) {
                Notifications.show(app, socket, chat, true);
            } finally {
                pending.finish();
            }
        }, "notification-action").start();
    }

    // One request to the daemon on its socket; true when it answered without
    // an error. Answers are JSON lines, as in internal/rpc/protocol.go.
    // shortcut: a send that takes longer than WAIT_MILLIS is shown as not
    // sent though it may still go; a queued send would fix it.
    private static boolean call(String socket, String method, JSONObject params)
    {
        try (LocalSocket connection = new LocalSocket()) {
            connection.connect(new LocalSocketAddress(socket, LocalSocketAddress.Namespace.FILESYSTEM));
            connection.setSoTimeout(WAIT_MILLIS);
            String id = "notification-" + System.nanoTime();
            JSONObject request = new JSONObject()
                .put("version", 1).put("id", id).put("method", method).put("params", params);
            OutputStream out = connection.getOutputStream();
            out.write((request.toString() + "\n").getBytes(StandardCharsets.UTF_8));
            out.flush();
            BufferedReader in = new BufferedReader(new InputStreamReader(connection.getInputStream(), StandardCharsets.UTF_8));
            for (String line; (line = in.readLine()) != null; ) {
                JSONObject answer = new JSONObject(line);
                if (id.equals(answer.optString("id")))
                    return answer.isNull("error");
            }
        } catch (IOException | JSONException failed) {
            // Not answered: the caller shows it.
        }
        return false;
    }
}
