import type { HistoryRun, RobotStatus } from '$lib/sdk';
import type { IconName } from '$lib/kit/icons';
import { duration, runClock, runDay } from './format';

// The robot's state in words. The phone app says the same.

/** The clean going on: when it started and, while it is paused, since when. */
export type RunClock = { started: number; pausedAt?: number };

type Look = { name: string; tone?: 'calm' | 'busy' | 'warn' | 'problem' };

/** The state's name and the color of its dot (hb-dot): red when the robot stands somewhere and needs a hand. */
export function stateLook(robot: RobotStatus | null, offline: boolean): Look {
	if (offline) return { name: 'Offline', tone: 'warn' };
	return needsAHand(robot) ? { ...lookOf(robot), tone: 'problem' } : lookOf(robot);
}

/** Something is wrong and the robot stands still away from its dock. On the dock or on its way a problem can wait. */
export function needsAHand(robot: RobotStatus | null): boolean {
	return !!robot?.problems?.length && !robot.docked && robot.state !== 'cleaning' && robot.state !== 'returning';
}

function lookOf(robot: RobotStatus | null): Look {
	switch (robot?.state) {
		case undefined:
			return { name: 'Connecting…' };
		case 'cleaning':
			return { name: 'Cleaning', tone: 'busy' };
		case 'returning':
			return { name: 'Returning to dock', tone: 'calm' };
		case 'paused':
			return { name: 'Paused', tone: 'warn' };
		case 'error':
			return { name: 'Needs attention', tone: 'problem' };
		case 'docked':
			return { name: robot?.charging ? 'Charging' : 'Docked', tone: 'calm' };
		default:
			return { name: 'Idle' };
	}
}

/** The line under the state: how long this clean takes so far, or when the last one was. "" when there is nothing to say. */
export function stateDetail(robot: RobotStatus | null, offline: boolean, clock: RunClock | null, last: HistoryRun | null, now: number): string {
	if (!robot) return '';
	if (offline) return `Last known: ${stateLook(robot, false).name}`;
	if (robot.state === 'returning') return 'On the way to the dock';
	if (robot.state === 'cleaning' || robot.state === 'paused') {
		// the start is by the robot's clock: one that runs ahead of this computer's gives a negative time, left out
		const seconds = clock ? Math.floor(((clock.pausedAt ?? now) - clock.started) / 1000) : -1;
		if (seconds < 0) return '';
		if (robot.state === 'paused') return seconds < 60 ? 'Paused after less than a minute' : `Paused after ${duration(seconds)}`;
		return seconds < 60 ? 'Just started' : `${duration(seconds)} so far`;
	}
	if (robot.state === 'error' || !last) return '';
	const parts = [`Last clean ${dayOf(last.started, now)} ${runClock(last.started)}`];
	if (last.seconds >= 60) parts.push(duration(last.seconds));
	if (last.areaM2 > 0) parts.push(`about ${last.areaM2.toFixed(last.areaM2 >= 10 ? 0 : 1)} m²`);
	return parts.join(' · ');
}

function dayOf(ms: number, now: number): string {
	const day = new Date(ms).toDateString();
	const yesterday = new Date(now);
	yesterday.setDate(yesterday.getDate() - 1);
	if (day === new Date(now).toDateString()) return 'today';
	return day === yesterday.toDateString() ? 'yesterday' : runDay(ms);
}

export function batteryIcon(level: number, charging: boolean): IconName {
	if (level < 0) return 'battery-unknown';
	if (charging) return 'battery-charging';
	if (level >= 65) return 'battery-3';
	if (level >= 35) return 'battery-2';
	return level >= 12 ? 'battery-1' : 'battery-0';
}
