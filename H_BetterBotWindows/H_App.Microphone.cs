using System.ComponentModel;
using System.Text.Json;

namespace H_BetterBot;

/// <summary>
/// Talk on the robot's Remote Control page: the page asks for the microphone, gets its sound from here and sends it to the
/// robot itself. At home that page has no https, and without it WebView2 gives no page the microphone.
/// </summary>
public sealed partial class H_App
{
    H_Microphone? microphone;

    void StartMicrophone()
    {
        StopMicrophone();
        H_Microphone? mine = null;
        // on the microphone's thread; what comes after it was closed is dropped
        void Tell(object news)
        {
            try
            {
                form.BeginInvoke(() =>
                {
                    if (mine != null && microphone == mine) form.TellRobotPage(JsonSerializer.Serialize(news, PageJson));
                });
            }
            catch (InvalidOperationException) { } // the window is gone, the app is ending
        }
        try
        {
            microphone = mine = new H_Microphone(settings.Microphone, sound => Tell(new { sound = Convert.ToBase64String(sound) }), why => Tell(new { noMicrophone = why }));
        }
        catch (Win32Exception e)
        {
            form.TellRobotPage(JsonSerializer.Serialize(new { noMicrophone = e.Message }, PageJson));
        }
    }

    /// <summary>The microphones to choose from on the page, and the chosen one; "" = the one Windows uses for calls.</summary>
    void TellMicrophones()
    {
        var all = H_Microphone.All();
        var chosen = all.Any(d => d.Id == settings.Microphone) ? settings.Microphone : "";
        form.TellRobotPage(JsonSerializer.Serialize(new { microphones = new { chosen, all } }, PageJson));
    }

    void UseMicrophone(string id)
    {
        settings.Microphone = id == "" ? null : id;
        settings.Save();
        TellMicrophones();
        if (microphone != null) StartMicrophone();
    }

    /// <summary>The page doesn't want it any more, or isn't there any more.</summary>
    public void StopMicrophone()
    {
        microphone?.Dispose();
        microphone = null;
    }
}
