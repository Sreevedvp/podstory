import { ComponentFixture, TestBed } from '@angular/core/testing';
import type { Container } from '../shared/api';
import { PodTree } from './pod-tree';

describe('PodTree', () => {
  let fixture: ComponentFixture<PodTree>;
  let page: HTMLElement;
  let opened: string[][];

  const pod = (name: string, extra: Partial<Container> = {}, container = 'app'): Container => ({
    namespace: 'n', pod: name, container, state: 'running', ready: true, restarts: 0, ...extra,
  });
  const failing = { state: 'waiting', reason: 'CrashLoopBackOff', ready: false } as const;
  const show = (containers: Container[], selected: string[] = []) => {
    fixture = TestBed.createComponent(PodTree);
    page = fixture.nativeElement as HTMLElement;
    opened = [];
    fixture.componentInstance.open.subscribe((keys) => opened.push(keys));
    fixture.componentRef.setInput('containers', containers);
    fixture.componentRef.setInput('selected', selected);
    fixture.detectChanges();
  };
  const names = () => [...page.querySelectorAll('.pod .open')].map((e) => e.textContent);
  const click = (selector: string) => {
    page.querySelector<HTMLElement>(selector)!.click();
    fixture.detectChanges();
  };

  it('uses one line for each pod, with failing ones first', () => {
    show([pod('web-7d9c5b6f4-aaaaa'), pod('web-7d9c5b6f4-bbbbb', failing), pod('job')]);
    expect(names()).toEqual(['7d9c5b6f4-bbbbb', '7d9c5b6f4-aaaaa', 'job']);
    expect(page.querySelectorAll('.row')).toHaveLength(3);
    expect(page.querySelector('.bad')?.textContent).toBe('1 failing');
    click('.attention');
    expect(names()).toEqual(['web-7d9c5b6f4-bbbbb']);
  });

  it('lists containers only for an open pod or on request', () => {
    const two = [pod('api', {}, 'api'), pod('api', failing, 'proxy')];
    show(two);
    expect(page.querySelectorAll('.container')).toHaveLength(0);
    click('.pod .open');
    // The container with the problem is the one to look at.
    expect(opened).toEqual([['api/proxy']]);
    click('.more');
    expect(page.querySelectorAll('.container')).toHaveLength(2);
    show(two, ['api/proxy']);
    expect(page.querySelector('.container.chosen')?.textContent).toContain('proxy');
  });

  it('stays short with hundreds of pods', () => {
    const many = Array.from({ length: 40 }, (_, w) =>
      Array.from({ length: 10 }, (_, p) => pod(`service-${w}-7d9c5b6f4-pod${p}x`, w === 20 && p === 3 ? failing : {})),
    ).flat();
    show(many);
    expect(page.querySelectorAll('.workload')).toHaveLength(40);
    // Only the group with a problem is open. It comes first and shows the problem.
    expect(names()).toEqual(['7d9c5b6f4-pod3x']);
    expect(page.querySelector('.label')?.textContent).toBe('service-20');
    click('.rest');
    expect(names()).toHaveLength(10);
    const filter = page.querySelector<HTMLInputElement>('input[type=search]')!;
    filter.value = 'service-7-';
    filter.dispatchEvent(new Event('input'));
    fixture.detectChanges();
    expect(names()).toHaveLength(10);
  });
});
