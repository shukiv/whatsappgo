package org.whatsappgo.app;

import android.app.Notification;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.IBinder;
import android.util.Log;

// Keeps the app's process, and the WhatsApp connection inside it, running
// while the window is in the background. Android freezes a background app's
// process within minutes; one with a foreground service is left running. The
// service does nothing itself: the connection is the daemon's, in this same
// process.
public class ConnectionService extends Service
{
    private static final int NOTIFICATION_ID = 1;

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
        Notifications.createChannels(this);
        Intent open = new Intent(this, WhatsAppGoActivity.class)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        Notification notification = new Notification.Builder(this, Notifications.CHANNEL_CONNECTION)
            .setSmallIcon(Notifications.smallIcon(this))
            .setContentTitle("WhatsAppGo")
            // Not "Connected": this notice does not follow the connection.
            .setContentText("Staying connected so new messages arrive")
            .setContentIntent(PendingIntent.getActivity(this, 0, open, PendingIntent.FLAG_IMMUTABLE))
            .setOngoing(true)
            .build();
        try {
            if (Build.VERSION.SDK_INT >= 34)
                startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
            else
                startForeground(NOTIFICATION_ID, notification);
        } catch (RuntimeException e) {
            Log.w("WhatsAppGo", "the connection service could not run in the foreground: " + e);
            stopSelf();
        }
        // Restarted on its own in a new process the service would bring no
        // connection back with it, only a notification claiming one.
        return START_NOT_STICKY;
    }

    @Override
    public IBinder onBind(Intent intent)
    {
        return null;
    }
}
