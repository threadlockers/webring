(function () {
  const search = document.getElementById("search");
  const status = document.getElementById("search-status");
  const empty = document.getElementById("empty");
  const members = document.getElementById("members");
  const sections = [
    document.getElementById("founders-section"),
    document.getElementById("members-section"),
  ];
  const items = Array.from(document.querySelectorAll(".member-list li"));

  // Shuffle the directory without changing the ring's previous/next order.
  const shuffled = Array.from(members.children);
  for (let i = shuffled.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [shuffled[i], shuffled[j]] = [shuffled[j], shuffled[i]];
  }
  members.replaceChildren(...shuffled);

  function filter() {
    const terms = search.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
    let matches = 0;
    items.forEach(function (item) {
      item.hidden = !terms.every(term => item.dataset.search.includes(term));
      if (!item.hidden) matches++;
    });
    sections.forEach(function (section) {
      section.hidden = !Array.from(section.querySelectorAll("li")).some(item => !item.hidden);
    });
    status.textContent = terms.length ? `${matches} of ${items.length} members found.` : "";
    empty.hidden = matches !== 0;
  }

  search.addEventListener("input", filter);
  document.getElementById("search-controls").hidden = false;
  filter();
})();
