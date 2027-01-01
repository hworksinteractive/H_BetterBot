namespace H_BetterBot;

/// <summary>
/// Progress for one of the app's pages, on the UI thread and at most five times a second: every report draws the whole
/// page again.
/// </summary>
public sealed class H_PageProgress(Action<double> show) : Progress<double>(show)
{
    long shownAt;

    protected override void OnReport(double value)
    {
        var now = Environment.TickCount64;
        if (value < 1 && now - Interlocked.Read(ref shownAt) < 200) return;
        Interlocked.Exchange(ref shownAt, now);
        base.OnReport(value);
    }
}
