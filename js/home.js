(() => {
  const stage = document.querySelector(".tour .stage");
  const controls = document.querySelector(".tour .controls");
  const steps = [...controls.querySelectorAll("[role=tab]")];
  const play = controls.querySelector(".play");
  let current = 0;
  let timer;

  function show(index) {
    current = index;
    steps.forEach((step, i) => {
      step.setAttribute("aria-selected", String(i === index));
      step.tabIndex = i === index ? 0 : -1;
      stage.children[i].hidden = i !== index;
    });
  }

  function pause() {
    clearInterval(timer);
    timer = null;
    play.firstElementChild.hidden = false;
    play.lastElementChild.hidden = true;
  }

  steps.forEach((step, index) => step.addEventListener("click", () => {
    pause();
    show(index);
  }));
  controls.querySelector(".tour-tabs").addEventListener("keydown", event => {
    const next = { ArrowRight: current + 1, ArrowLeft: current - 1, Home: 0, End: steps.length - 1 };
    if (!Object.hasOwn(next, event.key)) return;
    event.preventDefault();
    pause();
    show((next[event.key] + steps.length) % steps.length);
    steps[current].focus();
  });
  play.addEventListener("click", () => {
    if (timer) return pause();
    play.firstElementChild.hidden = true;
    play.lastElementChild.hidden = false;
    if (current === steps.length - 1) show(0);
    timer = setInterval(() => {
      if (current === steps.length - 1) return pause();
      show(current + 1);
    }, 4000);
  });
  document.addEventListener("visibilitychange", pause);
  stage.addEventListener("click", pause);
  show(0);
  controls.hidden = false;

  function revealTarget() {
    const target = document.getElementById(location.hash.slice(1));
    if (!target || !target.closest(".home")) return;
    const details = target.closest("details");
    if (details) details.open = true;
    const tab = steps.find(step => step.id === target.id || step.getAttribute("aria-controls") === target.id);
    if (tab) {
      pause();
      show(steps.indexOf(tab));
    }
    if (details || tab) target.scrollIntoView();
  }
  revealTarget();
  window.addEventListener("hashchange", revealTarget);
})();
