namespace H_BetterBot;

/// <summary>How far an update of the robot started from away is; none = nothing to show.</summary>
public enum H_AwayUpdate { None, Asking, Working, Done, Failed }

/// <summary>
/// The robot's update while this PC is away from home. At home the install page sends the files; through the relay the
/// robot is told to fetch the release itself, which robots do from 1.7.0 on.
/// </summary>
public sealed partial class H_App
{
    const string FirstRobotUpdatedFromAnywhere = "1.7.0";

    H_AwayUpdate awayUpdate;
    string awayUpdateTo = "";
    string awayUpdateText = "";

    /// <summary>Why the robot can't take an update now, null when it can. The robot itself refuses for the same reasons.</summary>
    string? RobotUpdateLocked()
    {
        if (robot is { ViaRelay: true } away)
        {
            if (H_Updater.IsNewer(FirstRobotUpdatedFromAnywhere, away.Status?.Version ?? ""))
                return "The robot still runs a version that takes updates only on your home network. Do this one at home: after it, updates work from anywhere.";
            if (state == null) return "Sign in to the robot first.";
        }
        return state switch
        {
            { State: "cleaning" or "paused" } => "The robot is cleaning. Update it when it's back on its dock.",
            { State: "returning" } => "The robot is on its way to its dock. Update it when it's there.",
            { Docked: false } => "The robot isn't on its dock, and it has to be there for an update.",
            { Battery: >= 0 and < 20 } => $"The battery is at {state.Battery}%. Let it charge to 20% first.",
            _ => null,
        };
    }

    void AskAwayUpdate()
    {
        if (awayUpdate == H_AwayUpdate.Working || robot is not { ViaRelay: true } || RobotUpdateVersion() is not { } version || RobotUpdateLocked() != null) return;
        awayUpdateTo = version;
        ShowAwayUpdate(H_AwayUpdate.Asking, "");
    }

    void CloseAwayUpdate()
    {
        if (awayUpdate != H_AwayUpdate.Working) ShowAwayUpdate(H_AwayUpdate.None, "");
    }

    void ShowAwayUpdate(H_AwayUpdate step, string text)
    {
        awayUpdate = step;
        awayUpdateText = text;
        if (step == H_AwayUpdate.Working) RefreshUpdateStrip(); // it stops offering the update right away
        Publish();
    }

    async Task StartAwayUpdateAsync()
    {
        if (awayUpdate != H_AwayUpdate.Asking || robot is not { ViaRelay: true } client) return;
        var from = client.Status?.Version ?? "";
        ShowAwayUpdate(H_AwayUpdate.Working, AwayInstalling);
        try
        {
            await client.FetchUpdateAsync();
        }
        catch (H_RobotException e)
        {
            ShowAwayUpdate(H_AwayUpdate.Failed, e.Message);
            return;
        }
        var (end, said) = await FollowAwayUpdateAsync(client, from);
        ShowAwayUpdate(end, said);
        // its restart ended the app's session too, and the bar shows the version it runs now
        if (client == robot) await ConnectAsync();
    }

    string AwayInstalling => $"The robot is downloading and checking H Better Bot {awayUpdateTo}…";

    /// <summary>
    /// The robot answers the go at once and works behind it: its state and its version say how that ended. It fetches the
    /// newest release itself, so any version above [from] is a good end, also one newer than the app had seen.
    /// </summary>
    async Task<(H_AwayUpdate End, string Said)> FollowAwayUpdateAsync(H_RobotClient client, string from)
    {
        var start = DateTimeOffset.Now;
        DateTimeOffset? quietSince = null;
        var wasAway = false;
        // as long as the phone app waits: 12 minutes in all, 4 without a word
        while (DateTimeOffset.Now - start < TimeSpan.FromMinutes(12) && !(DateTimeOffset.Now - quietSince > TimeSpan.FromMinutes(4)))
        {
            await Task.Delay(3000);
            if (client != robot) return (H_AwayUpdate.None, "");
            var runs = (await client.LookAsync())?.Version;
            if (runs != null && H_Updater.IsNewer(runs, from)) return (H_AwayUpdate.Done, $"Your robot now runs H Better Bot {runs}.");
            if (runs == null)
            {
                wasAway = true;
                quietSince ??= DateTimeOffset.Now;
                ShowAwayUpdate(H_AwayUpdate.Working, "H Better Bot is restarting on the robot. This takes about a minute.");
                continue;
            }
            quietSince = null;
            try
            {
                var (now, error) = await client.SoftwareAsync();
                if (now == "error") return (H_AwayUpdate.Failed, error ?? $"The update didn't install. The robot keeps version {runs}.");
                if (now == "applying")
                {
                    if (awayUpdateText != AwayInstalling) ShowAwayUpdate(H_AwayUpdate.Working, AwayInstalling); // only the line was gone
                    continue;
                }
            }
            catch (H_RobotException e)
            {
                // signed out = it has restarted; any other miss is the line, and the next look tells
                if (e.Status != System.Net.HttpStatusCode.Unauthorized || !wasAway) continue;
            }
            return (H_AwayUpdate.Failed, $"The new version didn't start, so the robot went back to version {runs} by itself. Nothing else changed.");
        }
        return (H_AwayUpdate.Failed, "The robot hasn't answered for a few minutes. Give it some more time. If it still doesn't answer, switch it off and on " +
            "with its switch when you're home: it starts the version that works.");
    }
}
