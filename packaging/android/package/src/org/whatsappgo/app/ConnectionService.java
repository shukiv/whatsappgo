package org.whatsappgo.app;

import android.app.Notification;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.IBinder;
import android.util.Log;

// Keeps the app's process, and the WhatsApp connection inside it, running
// while the window is in the background. Android freezes a background app's
// process within minutes; one with a foreground service is left running. The
// connection is the daemon's, in this same process.
//
// Qt ends the process when the window is closed or swiped away from the
// recent apps. Android then starts this service again on its own, in a new
// process without the window, and the service starts the daemon for every
// account the window last ran, so messages and their notifications keep
// coming (cmd/whatsappd/jni_android.c).
public class ConnectionService extends Service
{
    private static final int NOTIFICATION_ID = 1;
    // Each account the window started a daemon for, with its directories.
    private static final String DAEMONS = "daemons";

    private static native int startDaemon(Context context, String profile, String dataHome, String cacheHome,
                                          String runtimeDir);

    // Called by the window each time it starts an account's daemon.
    public static void remember(Context context, String profile, String dataHome, String cacheHome,
                                String runtimeDir)
    {
        context.getApplicationContext().getSharedPreferences(DAEMONS, Context.MODE_PRIVATE).edit()
            .putString(profile, dataHome + "\n" + cacheHome + "\n" + runtimeDir)
            .apply();
    }

    // Called by the window when an account is removed. Written at once: the
    // process can end any moment after, and a removed account must not come back.
    public static void forget(Context context, String profile)
    {
        context.getApplicationContext().getSharedPreferences(DAEMONS, Context.MODE_PRIVATE).edit()
            .remove(profile)
            .commit();
    }

    private static void startDaemons(Context context)
    {
        SharedPreferences daemons = context.getApplicationContext().getSharedPreferences(DAEMONS, Context.MODE_PRIVATE);
        if (daemons.getAll().isEmpty())
            return;
        try {
            // With the window it is loaded already, and this does nothing.
            System.loadLibrary("whatsappd");
        } catch (UnsatisfiedLinkError e) {
            Log.w("WhatsAppGo", "the WhatsApp backend could not be loaded: " + e);
            return;
        }
        for (String profile : daemons.getAll().keySet()) {
            String[] dirs = daemons.getString(profile, "").split("\n", -1);
            if (dirs.length != 3) {
                Log.w("WhatsAppGo", "no directories were saved for the account " + profile);
                continue;
            }
            int started = startDaemon(context.getApplicationContext(), profile, dirs[0], dirs[1], dirs[2]);
            if (started != 0)
                Log.w("WhatsAppGo", "the daemon for the account " + profile + " did not start: " + started);
        }
    }

    static void start(Context context)
    {
        Context app = context.getApplicationContext();
        try {
            app.startForegroundService(new Intent(app, ConnectionService.class));
        } catch (RuntimeException e) {
            Log.w("WhatsAppGo", "the connection service did not start: " + e);
        }
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId)
    {
        // A null intent is Android starting the service again by itself.
        if (intent == null)
            Log.i("WhatsAppGo", "the connection service was restarted without the window");
        Notifications.createChannels(this);
        Intent open = new Intent(this, WhatsAppGoActivity.class)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        Notification notification = new Notification.Builder(this, Notifications.CHANNEL_CONNECTION)
            .setSmallIcon(Notifications.smallIcon(this))
            .setContentTitle("WhatsAppGo")
            .setContentText("Connected, so new messages arrive")
            .setContentIntent(PendingIntent.getActivity(this, 0, open, PendingIntent.FLAG_IMMUTABLE))
            .setOngoing(true)
            .build();
        try {
            if (Build.VERSION.SDK_INT >= 34)
                startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
            else
                startForeground(NOTIFICATION_ID, notification);
        } catch (RuntimeException e) {
            // Android 12 and later refuse this in the background unless the
            // app may ignore battery optimisation, which the app asks for.
            Log.w("WhatsAppGo", "the connection service could not run in the foreground: " + e);
            stopSelf();
            return START_NOT_STICKY;
        }
        startDaemons(this);
        // Started again after Qt ended the process, it brings the connection
        // back: startDaemons above.
        return START_STICKY;
    }

    @Override
    public IBinder onBind(Intent intent)
    {
        return null;
    }
}
