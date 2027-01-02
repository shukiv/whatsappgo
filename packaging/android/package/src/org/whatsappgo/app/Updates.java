package org.whatsappgo.app;

import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Build;
import android.provider.Settings;
import android.util.Log;

import androidx.core.content.FileProvider;

import java.io.File;

// Hands a downloaded release APK to Android's own installer. The daemon has
// already checked it against the release's SHA256SUMS. The release key signs
// every release, so the installer takes it as an update of this app, keeps
// its data, and asks before it installs.
public class Updates
{
    static final int STARTED = 0;
    static final int NEEDS_PERMISSION = 1;
    static final int FAILED = 2;

    // Called from the window (updateinstaller.cpp). Returns STARTED when the
    // installer is open, NEEDS_PERMISSION when Android's "install unknown
    // apps" page for this app was opened instead, FAILED otherwise.
    public static int install(Context context, String path)
    {
        Context app = context.getApplicationContext();
        File apk = new File(path);
        if (!apk.isFile() || !apk.getName().endsWith(".apk"))
            return FAILED;
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                    && !app.getPackageManager().canRequestPackageInstalls()) {
                Intent allow = new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                        Uri.parse("package:" + app.getPackageName()));
                allow.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                app.startActivity(allow);
                return NEEDS_PERMISSION;
            }
            Uri uri = FileProvider.getUriForFile(app, app.getPackageName() + ".qtprovider", apk);
            Intent install = new Intent(Intent.ACTION_VIEW);
            install.setDataAndType(uri, "application/vnd.android.package-archive");
            install.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
            app.startActivity(install);
            return STARTED;
        } catch (IllegalArgumentException | ActivityNotFoundException | SecurityException e) {
            Log.w("WhatsAppGo", "the update could not be handed to the installer: " + e);
            return FAILED;
        }
    }
}
