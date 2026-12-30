package org.whatsappgo.app;

import android.content.Intent;

import org.qtproject.qt.android.bindings.QtActivity;

// The app's window. It is Qt's activity with two additions: a notification
// tapped while the app is open hands its chat over (singleTop delivers it to
// onNewIntent, and getIntent() would otherwise keep returning the launch
// intent), and the app knows whether it is on screen, so a message that
// arrives while the reader is looking at it does not also ring.
public class WhatsAppGoActivity extends QtActivity
{
    @Override
    protected void onNewIntent(Intent intent)
    {
        super.onNewIntent(intent);
        setIntent(intent);
    }

    @Override
    protected void onResume()
    {
        super.onResume();
        Notifications.setAppVisible(this, true);
    }

    @Override
    protected void onPause()
    {
        Notifications.setAppVisible(this, false);
        super.onPause();
    }
}
