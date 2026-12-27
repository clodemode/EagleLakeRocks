Feature: A dedication is read one rock at a time, never as a list
  Dedications name real people. Each shows on its own rock's page; nothing the
  public can open holds them all. Checked by handlers_test.go. Every name in the
  tests is made up.

  Scenario: No page or download that lists the rocks holds a dedication
    Given two rocks on a lake, each with a dedication
    When the lake's page, its GeoJSON and its CSV are opened, signed in or not
    Then each lists both rocks
    And none holds either dedication

  Scenario: A rock's own page shows its dedication and no other
    Given two rocks on a lake, each with a dedication
    When a visitor opens the page of the first
    Then it shows the first dedication
    And it does not hold the second
